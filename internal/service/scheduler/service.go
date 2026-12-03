// Package scheduler owns the content operations: the Asynq (or in-process)
// task queue, the AI article generation task, publishing, search engine
// pushes and the cron-like "daily publish quota" tick.
package scheduler

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/woo/ai-seo-system/internal/cache"
	"github.com/woo/ai-seo-system/internal/config"
	"github.com/woo/ai-seo-system/internal/model"
	"github.com/woo/ai-seo-system/internal/repository"
	"github.com/woo/ai-seo-system/internal/service/imagegen"
	"github.com/woo/ai-seo-system/internal/service/llm"
	"github.com/woo/ai-seo-system/internal/service/seo_push"
)

// Task type names.
const (
	TypeGenerate = "article:generate"
	TypePush     = "article:push"
	TypeSocial   = "article:social"
	TypeWebhook  = "article:webhook"
	TypeTick     = "scheduler:tick"
)

// Setting keys for covers / keyword hygiene / optional AI image API.
const (
	KeyCoverTemplate    = "content.cover_image_template" // legacy URL template ({slug}/{keyword})
	KeyImageAIBaseURL   = "image.base_url"
	KeyImageAIAPIKey    = "image.api_key"
	KeyImageAIModel     = "image.model"
	KeyKeywordBlacklist = "content.keyword_blacklist"
)

type GeneratePayload struct {
	KeywordID   uint `json:"keyword_id"`
	AutoPublish bool `json:"auto_publish"`
}

type PushPayload struct {
	ArticleID uint `json:"article_id"`
}

type SocialPayload struct {
	ArticleID uint `json:"article_id"`
}

type WebhookTask struct {
	ArticleID uint   `json:"article_id"`
	Event     string `json:"event"`
}

// Queue abstracts Asynq (Redis) and the in-process fallback queue.
type Queue interface {
	EnqueueGenerate(ctx context.Context, p GeneratePayload) error
	EnqueuePush(ctx context.Context, p PushPayload) error
	EnqueueSocial(ctx context.Context, p SocialPayload) error
	EnqueueWebhook(ctx context.Context, p WebhookTask) error
	Close() error
}

type Service struct {
	Repos    *repository.Repos
	Cache    *cache.Cache
	Pusher   *seo_push.Pusher
	Webhooks *WebhookSender
	// Dispatcher runs in-process webhook deliveries (LocalQueue mode); with
	// Asynq the deliveries are durable Redis tasks instead.
	Dispatcher *WebhookDispatcher
	Cfg        *config.Config

	queue Queue

	// lifecycle of background work started by the service itself (manual ticks)
	ctx  context.Context
	stop context.CancelFunc
	bg   sync.WaitGroup

	tickMu    sync.Mutex // one tick at a time per process
	pruneMu   sync.Mutex
	lastPrune time.Time
}

// webhookBuffer bounds the in-process delivery backlog.
const webhookBuffer = 1024

func NewService(cfg *config.Config, repos *repository.Repos, c *cache.Cache, pusher *seo_push.Pusher) *Service {
	ctx, stop := context.WithCancel(context.Background())
	return &Service{
		Repos: repos, Cache: c, Pusher: pusher, Cfg: cfg,
		Webhooks:   NewWebhookSender(),
		Dispatcher: NewWebhookDispatcher(WebhookConcurrency, webhookBuffer),
		ctx:        ctx, stop: stop,
	}
}

// Close stops background ticks and drains pending webhook deliveries; ctx
// bounds how long it waits.
func (s *Service) Close(ctx context.Context) error {
	s.stop()
	done := make(chan struct{})
	go func() {
		s.bg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
	return s.Dispatcher.Shutdown(ctx)
}

// RunTickAsync starts a scheduler tick in the background unless the service
// is shutting down. Overlapping ticks are skipped by HandleTick itself.
func (s *Service) RunTickAsync() bool {
	if s.ctx.Err() != nil {
		return false
	}
	s.bg.Add(1)
	go func() {
		defer s.bg.Done()
		if err := s.HandleTick(s.ctx); err != nil {
			log.Printf("[tick] manual run: %v", err)
		}
	}()
	return true
}

func (s *Service) SetQueue(q Queue) { s.queue = q }

// Generator builds an LLM generator from the *current* settings so changes made
// in the dashboard take effect without a restart.
func (s *Service) Generator() *llm.Generator {
	cfg := llm.ConfigFromSettings(s.Repos.Settings.Get)
	return &llm.Generator{Client: llm.NewClient(cfg)}
}

// SiteBaseURL returns scheme://domain for push notifications.
func (s *Service) SiteBaseURL(site *model.Site) string { return s.Cfg.SiteBaseURL(site.Domain) }

// ---------- enqueue helpers ----------

// QueueGeneration claims the keywords (pending/failed -> generating) and
// enqueues one generation task per keyword. It returns how many were queued.
func (s *Service) QueueGeneration(ctx context.Context, keywordIDs []uint, autoPublish bool) (int, error) {
	if s.queue == nil {
		return 0, errors.New("queue is not initialised")
	}
	queued := 0
	for _, id := range keywordIDs {
		ok, err := s.Repos.Keywords.Claim(id)
		if err != nil {
			return queued, err
		}
		if !ok {
			continue
		}
		if err := s.queue.EnqueueGenerate(ctx, GeneratePayload{KeywordID: id, AutoPublish: autoPublish}); err != nil {
			_ = s.Repos.Keywords.SetStatus(id, model.KeywordPending, "")
			return queued, err
		}
		queued++
	}
	return queued, nil
}

// ---------- task handlers ----------

// HandleGenerate runs the AI pipeline for one keyword and stores a draft article.
func (s *Service) HandleGenerate(ctx context.Context, p GeneratePayload) error {
	kw, err := s.Repos.Keywords.Get(p.KeywordID)
	if err != nil {
		return nil // keyword was deleted meanwhile; nothing to retry
	}
	if kw.Status != model.KeywordGenerating {
		return nil
	}
	if exists, _ := s.Repos.Articles.ExistsForKeyword(kw.ID); exists {
		return s.Repos.Keywords.SetStatus(kw.ID, model.KeywordDrafted, "")
	}
	site, err := s.Repos.Sites.Get(kw.SiteID)
	if err != nil {
		_ = s.Repos.Keywords.SetStatus(kw.ID, model.KeywordFailed, "site not found")
		return nil
	}

	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()

	fail := func(err error) error {
		log.Printf("[generate] keyword #%d %q failed: %v", kw.ID, kw.Keyword, err)
		_ = s.Repos.Keywords.SetStatus(kw.ID, model.KeywordFailed, err.Error())
		return nil
	}

	var targets []llm.LinkTarget
	if cands, err := s.Repos.Articles.LinkCandidates(site.ID, 0, 300); err == nil {
		for _, c := range cands {
			if !strings.EqualFold(c.Keyword, kw.Keyword) {
				targets = append(targets, llm.LinkTarget{Keyword: c.Keyword, Slug: c.Slug})
			}
		}
	}

	out, err := s.Generator().GenerateArticle(ctx, llm.ArticleInput{
		Keyword: kw.Keyword, Intent: kw.Intent, Language: site.Language, SiteName: site.Name, Links: targets,
		Profile: site.Profile(), Market: site.Market(),
	})
	if err != nil {
		return fail(err)
	}

	slug := out.Slug
	if slug == "" {
		slug = llm.Slugify(kw.Keyword)
	}
	if slug == "" {
		slug = "post-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	art := &model.Article{
		SiteID:          site.ID,
		KeywordID:       kw.ID,
		Slug:            slug,
		Title:           out.Title,
		MetaDescription: out.MetaDescription,
		ContentHTML:     out.HTML,
		ContentMarkdown: out.Markdown,
		CoverImageURL:   "",
		FAQJSON:         out.FAQs,
		Status:          model.ArticleDraft,
		Category:        kw.ClusterGroup,
		Tags:            out.Tags,
		PromptProfile:   out.Profile,
		Drama:           out.Drama,
	}
	if err := s.Repos.Articles.CreateUniqueSlug(art); err != nil {
		return fail(err)
	}
	if cover := s.ensureCover(ctx, site, art); cover != "" {
		_ = s.Repos.DB.Model(art).Update("cover_image_url", cover).Error
		art.CoverImageURL = cover
	}
	if err := s.Repos.Keywords.SetStatus(kw.ID, model.KeywordDrafted, ""); err != nil {
		return err
	}
	if kw.ClusterGroup != "" {
		_ = s.EnsureTopic(ctx, site, kw.ClusterGroup, kw.Vertical)
	}
	log.Printf("[generate] keyword #%d %q -> article #%d (%d internal links)", kw.ID, kw.Keyword, art.ID, out.InternalLinks)

	if p.AutoPublish {
		return s.Publish(ctx, art.ID)
	}
	return nil
}

func (s *Service) coverURL(keyword, slug string) string {
	tpl := strings.TrimSpace(s.Repos.Settings.GetOr(KeyCoverTemplate, ""))
	if tpl == "" {
		return ""
	}
	return strings.NewReplacer("{slug}", slug, "{keyword}", urlEscape(keyword)).Replace(tpl)
}

// ensureCover returns an existing template URL, or generates/saves an original cover.
func (s *Service) ensureCover(ctx context.Context, site *model.Site, art *model.Article) string {
	if art.CoverImageURL != "" {
		return art.CoverImageURL
	}
	if u := s.coverURL(art.Title, art.Slug); u != "" {
		return u
	}
	style := imagegen.ResolveStyle(site.ImageStyle, site.ThemeName)
	ai := imagegen.AIConfig{
		BaseURL: s.Repos.Settings.GetOr(KeyImageAIBaseURL, ""),
		APIKey:  s.Repos.Settings.GetOr(KeyImageAIAPIKey, ""),
		Model:   s.Repos.Settings.GetOr(KeyImageAIModel, ""),
	}
	res, err := imagegen.Generate(ctx, imagegen.Request{
		Title: art.Title, SiteName: site.Name, Category: art.Category, Style: style,
	}, ai)
	if err != nil || res == nil {
		log.Printf("[imagegen] article #%d: %v", art.ID, err)
		return ""
	}
	url, err := imagegen.SaveCover(s.Cfg.DataDir, site.ID, art.Slug, res.FileHash, res.PNG)
	if err != nil {
		log.Printf("[imagegen] save article #%d: %v", art.ID, err)
		return ""
	}
	return url
}

// EnsureTopic creates or refreshes a topic hub for a cluster group.
func (s *Service) EnsureTopic(ctx context.Context, site *model.Site, cluster, vertical string) error {
	cluster = strings.TrimSpace(cluster)
	if cluster == "" || site == nil {
		return nil
	}
	year := time.Now().Year()
	slug := llm.Slugify(cluster)
	if slug == "" {
		slug = fmt.Sprintf("topic-%d", time.Now().UnixNano())
	}
	title := fmt.Sprintf("%s 专题合集 %d", cluster, year)
	if site.Market() == model.MarketGlobal {
		title = fmt.Sprintf("%s Hub %d — Guides & Reviews", cluster, year)
	}
	intro := fmt.Sprintf("%s 相关内容聚合页，汇总最新评测、看点与入口指南，持续更新。", cluster)
	if site.Market() == model.MarketGlobal {
		intro = fmt.Sprintf("Curated guides, reviews and watch tips for %s. Updated regularly.", cluster)
	}
	t := &model.Topic{
		SiteID: site.ID, Slug: slug, Title: title, ClusterGroup: cluster, Vertical: vertical,
		MetaDescription: truncateRunes(intro, 150), Intro: intro,
	}
	if err := s.Repos.Topics.Upsert(t); err != nil {
		return err
	}
	if t.CoverImageURL == "" {
		style := imagegen.ResolveStyle(site.ImageStyle, site.ThemeName)
		res, err := imagegen.Generate(ctx, imagegen.Request{
			Title: title, SiteName: site.Name, Category: cluster, Style: style,
		}, imagegen.AIConfig{})
		if err == nil && res != nil {
			if url, err := imagegen.SaveCover(s.Cfg.DataDir, site.ID, "topic-"+slug, res.FileHash, res.PNG); err == nil {
				t.CoverImageURL = url
				_ = s.Repos.Topics.Upsert(t)
			}
		}
	}
	s.InvalidateSite(site.ID)
	// Topic hubs are high-value landing pages: push on create/refresh.
	s.PushTopic(ctx, site, t)
	return nil
}

// PushTopic notifies search engines about a topic hub URL.
func (s *Service) PushTopic(ctx context.Context, site *model.Site, topic *model.Topic) {
	if s.Pusher == nil || site == nil || topic == nil || topic.Slug == "" {
		return
	}
	pageURL := s.SiteBaseURL(site) + model.TopicPath(topic.Slug)
	googleJSON := s.Repos.Settings.GetOr(seo_push.KeyGoogleServiceAccount, "")
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	for _, r := range s.Pusher.PushAll(ctx, site, []string{pageURL}, googleJSON) {
		_ = s.Repos.PushLogs.Create(&model.PushLog{
			SiteID: site.ID, ArticleID: 0, Engine: r.Engine, URL: r.URL, Success: r.Success, Response: r.Response,
		})
		if !r.Success {
			log.Printf("[push] topic %s %s failed: %s", r.Engine, r.URL, r.Response)
		}
	}
}

// PushRecentURLs queues article re-pushes and immediately pushes topic hubs
// that were created/updated in the last 24 hours without a successful push.
func (s *Service) PushRecentURLs(ctx context.Context, siteID uint) (articlesQueued, topicsPushed int, err error) {
	site, err := s.Repos.Sites.Get(siteID)
	if err != nil {
		return 0, 0, err
	}
	since := time.Now().Add(-24 * time.Hour)
	arts, err := s.Repos.Articles.PendingPush(siteID, since, 200)
	if err != nil {
		return 0, 0, err
	}
	for _, art := range arts {
		if e := s.queue.EnqueuePush(ctx, PushPayload{ArticleID: art.ID}); e == nil {
			articlesQueued++
		}
	}
	topics, err := s.Repos.Topics.UpdatedSince(siteID, since)
	if err != nil {
		return articlesQueued, 0, err
	}
	for i := range topics {
		s.PushTopic(ctx, site, &topics[i])
		topicsPushed++
	}
	return articlesQueued, topicsPushed, nil
}

// BackfillCovers generates original covers for published articles missing one.
func (s *Service) BackfillCovers(ctx context.Context, siteID uint) (int, error) {
	site, err := s.Repos.Sites.Get(siteID)
	if err != nil {
		return 0, err
	}
	arts, err := s.Repos.Articles.WithoutCover(siteID, 500)
	if err != nil {
		return 0, err
	}
	n := 0
	for i := range arts {
		art := &arts[i]
		if cover := s.ensureCover(ctx, site, art); cover != "" {
			art.CoverImageURL = cover
			if err := s.Repos.Articles.Save(art); err == nil {
				n++
			}
		}
	}
	if n > 0 {
		s.InvalidateSite(siteID)
	}
	return n, nil
}

// RetryFailedKeywords resets failed keywords to pending for re-queueing.
func (s *Service) RetryFailedKeywords(siteID uint) (int64, error) {
	return s.Repos.Keywords.ResetFailed(siteID)
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// HandlePush notifies the search engines about a published article.
func (s *Service) HandlePush(ctx context.Context, p PushPayload) error {
	art, err := s.Repos.Articles.Get(p.ArticleID)
	if err != nil || art.Status != model.ArticlePublished {
		return nil
	}
	site, err := s.Repos.Sites.Get(art.SiteID)
	if err != nil {
		return nil
	}
	pageURL := s.SiteBaseURL(site) + model.ArticlePath(art.Slug)
	googleJSON := s.Repos.Settings.GetOr(seo_push.KeyGoogleServiceAccount, "")

	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	for _, r := range s.Pusher.PushAll(ctx, site, []string{pageURL}, googleJSON) {
		_ = s.Repos.PushLogs.Create(&model.PushLog{
			SiteID: site.ID, ArticleID: art.ID, Engine: r.Engine, URL: r.URL, Success: r.Success, Response: r.Response,
		})
		if !r.Success {
			log.Printf("[push] %s %s failed: %s", r.Engine, r.URL, r.Response)
		}
	}
	return nil
}

// ---------- publishing ----------

// Publish makes a draft public, updates the keyword, invalidates caches and
// asynchronously pushes the URL to the search engines.
func (s *Service) Publish(ctx context.Context, articleID uint) error {
	art, err := s.Repos.Articles.Get(articleID)
	if err != nil {
		return err
	}
	if art.Status == model.ArticlePublished {
		return nil
	}
	if site, serr := s.Repos.Sites.Get(art.SiteID); serr == nil {
		if cover := s.ensureCover(ctx, site, art); cover != "" && art.CoverImageURL == "" {
			_ = s.Repos.DB.Model(art).Update("cover_image_url", cover).Error
			art.CoverImageURL = cover
		}
		if art.Category != "" {
			_ = s.EnsureTopic(ctx, site, art.Category, "")
		}
	}
	now := time.Now()
	// Conditional update: concurrent publishers (tick vs. API vs. another
	// process) cannot both win, and columns written meanwhile (e.g. the social
	// pack) are not overwritten with this stale copy.
	won, err := s.Repos.Articles.MarkPublished(art.ID, now)
	if err != nil || !won {
		return err
	}
	art.Status = model.ArticlePublished
	art.PublishedAt = &now
	if art.KeywordID > 0 {
		_ = s.Repos.Keywords.SetStatus(art.KeywordID, model.KeywordPublished, "")
	}
	s.InvalidateSite(art.SiteID)
	if s.queue != nil {
		if err := s.queue.EnqueuePush(ctx, PushPayload{ArticleID: art.ID}); err != nil {
			log.Printf("[publish] enqueue push for article #%d failed: %v", art.ID, err)
		}
		s.queueDistribution(ctx, art)
	}
	return nil
}

// queueDistribution starts the post-publish social pipeline: generate the pack
// (which then fires social.generated), or notify the webhook right away.
func (s *Service) queueDistribution(ctx context.Context, art *model.Article) {
	site, err := s.Repos.Sites.Get(art.SiteID)
	if err != nil {
		return
	}
	llmReady := llm.ConfigFromSettings(s.Repos.Settings.Get).APIKey != ""
	switch {
	case site.AutoSocial && art.Social == nil && llmReady:
		if err := s.queue.EnqueueSocial(ctx, SocialPayload{ArticleID: art.ID}); err != nil {
			log.Printf("[publish] enqueue social pack for article #%d failed: %v", art.ID, err)
		}
	case site.WebhookURL != "":
		if err := s.queue.EnqueueWebhook(ctx, WebhookTask{ArticleID: art.ID, Event: EventArticlePublished}); err != nil {
			log.Printf("[publish] enqueue webhook for article #%d failed: %v", art.ID, err)
		}
	}
}

// ---------- social distribution ----------

// GenerateSocial derives and stores the social pack of one article. When the
// article is live and the site has a webhook, a social.generated delivery is queued.
func (s *Service) GenerateSocial(ctx context.Context, articleID uint) (*model.SocialPack, error) {
	art, err := s.Repos.Articles.Get(articleID)
	if err != nil {
		return nil, err
	}
	site, err := s.Repos.Sites.Get(art.SiteID)
	if err != nil {
		return nil, err
	}
	pack, err := s.Generator().GenerateSocial(ctx, llm.SocialInput{
		Market: site.Market(), Language: site.Language, SiteName: site.Name,
		Title: art.Title, Description: art.MetaDescription, Markdown: art.ContentMarkdown, Tags: art.Tags, Drama: art.Drama,
	})
	if err != nil {
		return nil, err
	}
	if err := s.Repos.Articles.SetSocial(art.ID, pack); err != nil {
		return nil, err
	}
	if art.Status == model.ArticlePublished && site.WebhookURL != "" && s.queue != nil {
		if err := s.queue.EnqueueWebhook(ctx, WebhookTask{ArticleID: art.ID, Event: EventSocialGenerated}); err != nil {
			log.Printf("[social] enqueue webhook for article #%d failed: %v", art.ID, err)
		}
	}
	return pack, nil
}

// HandleSocial is the async "generate after publish" task.
func (s *Service) HandleSocial(ctx context.Context, p SocialPayload) error {
	art, err := s.Repos.Articles.Get(p.ArticleID)
	if err != nil || art.Status != model.ArticlePublished || art.Social != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	if _, err := s.GenerateSocial(ctx, art.ID); err != nil {
		log.Printf("[social] article #%d: %v", art.ID, err)
		return err
	}
	log.Printf("[social] article #%d: social pack generated", art.ID)
	return nil
}

// HandleWebhook POSTs the article (and its social pack) to the site's webhook
// and records the outcome in the push log.
func (s *Service) HandleWebhook(ctx context.Context, p WebhookTask) error {
	art, err := s.Repos.Articles.Get(p.ArticleID)
	if err != nil || art.Status != model.ArticlePublished {
		return nil
	}
	site, err := s.Repos.Sites.Get(art.SiteID)
	if err != nil || site.WebhookURL == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	payload := buildWebhookPayload(p.Event, site, art, s.SiteBaseURL(site)+model.ArticlePath(art.Slug))
	res := s.Webhooks.Send(ctx, WebhookTarget{URL: site.WebhookURL, Secret: site.WebhookSecret}, payload)
	s.recordWebhookLog(site.ID, art.ID, p.Event, site.WebhookURL, res)
	_ = s.Repos.PushLogs.Create(&model.PushLog{
		SiteID: site.ID, ArticleID: art.ID, Engine: "webhook", URL: site.WebhookURL, Success: res.OK,
		Response: p.Event + ": " + res.Summary(),
	})
	if !res.OK {
		log.Printf("[webhook] %s for article #%d failed: %s", p.Event, art.ID, res.Summary())
	}
	return nil
}

// TestWebhook sends one sample article.published event (no retries) to target
// and records the result in WebhookLog (article_id = 0).
func (s *Service) TestWebhook(ctx context.Context, site *model.Site, target WebhookTarget) DeliveryResult {
	res := s.Webhooks.SendOnce(ctx, target, BuildTestWebhookPayload(site, s.SiteBaseURL(site)))
	s.recordWebhookLog(site.ID, 0, EventArticlePublished, target.URL, res)
	return res
}

func (s *Service) recordWebhookLog(siteID, articleID uint, event, targetURL string, res DeliveryResult) {
	if s.Repos == nil || s.Repos.WebhookLogs == nil {
		return
	}
	_ = s.Repos.WebhookLogs.Create(&model.WebhookLog{
		SiteID:          siteID,
		ArticleID:       articleID,
		Event:           event,
		TargetURL:       targetURL,
		StatusCode:      res.StatusCode,
		DurationMS:      res.DurationMS,
		Attempt:         res.Attempts,
		ErrorMsg:        res.Error,
		ResponseSnippet: res.Response,
	})
}

func (s *Service) Unpublish(articleID uint) error {
	art, err := s.Repos.Articles.Get(articleID)
	if err != nil {
		return err
	}
	if err := s.Repos.Articles.MarkDraft(art.ID); err != nil {
		return err
	}
	if art.KeywordID > 0 {
		_ = s.Repos.Keywords.SetStatus(art.KeywordID, model.KeywordDrafted, "")
	}
	s.InvalidateSite(art.SiteID)
	return nil
}

// RequestPush re-sends an already published article to the search engines.
func (s *Service) RequestPush(ctx context.Context, articleID uint) error {
	if s.queue == nil {
		return errors.New("queue is not initialised")
	}
	return s.queue.EnqueuePush(ctx, PushPayload{ArticleID: articleID})
}

// InvalidateSite drops the cached pages and sitemap of a site.
func (s *Service) InvalidateSite(siteID uint) {
	s.Cache.DeletePrefix(cache.SitePrefix(siteID))
}

// ---------- cron tick ----------

// HandleTick enforces every site's "articles per day" quota:
//  1. publishes drafts spread evenly over the day (drip feed),
//  2. keeps roughly one day of drafts buffered by queueing pending keywords.
func (s *Service) HandleTick(ctx context.Context) error {
	if !s.tickMu.TryLock() {
		log.Printf("[tick] previous tick still running; skipped")
		return nil
	}
	defer s.tickMu.Unlock()
	sites, err := s.Repos.Sites.ListActive()
	if err != nil {
		return err
	}
	now := time.Now()
	for i := range sites {
		if err := s.tickSite(ctx, &sites[i], now); err != nil {
			log.Printf("[tick] site %s: %v", sites[i].Domain, err)
		}
	}
	s.maybePrune(now)
	return nil
}

func (s *Service) tickSite(ctx context.Context, site *model.Site, now time.Time) error {
	daily := site.DailyPublishCount
	if daily <= 0 {
		return nil
	}
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	published, err := s.Repos.Articles.CountPublishedSince(site.ID, midnight)
	if err != nil {
		return err
	}

	// Quota unlocked so far today: one slot every 24h/daily.
	due := DueSlots(now.Sub(midnight), daily)
	if need := due - int(published); need > 0 {
		drafts, err := s.Repos.Articles.OldestDrafts(site.ID, need)
		if err != nil {
			return err
		}
		for _, d := range drafts {
			if err := s.Publish(ctx, d.ID); err != nil {
				log.Printf("[tick] publish article #%d: %v", d.ID, err)
			}
		}
	}

	if !site.AutoGenerate {
		return nil
	}
	if llm.ConfigFromSettings(s.Repos.Settings.Get).APIKey == "" {
		return nil // nothing to generate with until the LLM key is configured
	}
	drafts, err := s.Repos.Articles.CountDrafts(site.ID)
	if err != nil {
		return err
	}
	generating, err := s.Repos.Keywords.CountGenerating(site.ID)
	if err != nil {
		return err
	}
	if want := daily - int(drafts) - int(generating); want > 0 {
		pending, err := s.Repos.Keywords.PickPending(site.ID, want)
		if err != nil {
			return err
		}
		ids := make([]uint, 0, len(pending))
		for _, k := range pending {
			ids = append(ids, k.ID)
		}
		if n, err := s.QueueGeneration(ctx, ids, false); err != nil {
			return fmt.Errorf("queue generation: %w", err)
		} else if n > 0 {
			log.Printf("[tick] %s: queued %d keywords for generation", site.Domain, n)
		}
	}
	return nil
}

// DueSlots returns how many of the day's `daily` publish slots are unlocked
// after `elapsed` time since local midnight (the first slot opens at 00:00).
func DueSlots(elapsed time.Duration, daily int) int {
	if daily <= 0 {
		return 0
	}
	interval := (24 * time.Hour) / time.Duration(daily)
	due := int(elapsed/interval) + 1
	if due > daily {
		due = daily
	}
	return due
}

func (s *Service) maybePrune(now time.Time) {
	s.pruneMu.Lock()
	defer s.pruneMu.Unlock()
	if now.Sub(s.lastPrune) < 24*time.Hour {
		return
	}
	s.lastPrune = now
	// Roll up yesterday into DailyStat before pruning detail rows.
	yesterday := now.AddDate(0, 0, -1).Format("2006-01-02")
	s.rollupDailyStat(yesterday)
	// Also refresh today's snapshot so the dashboard can fall back immediately.
	s.rollupDailyStat(now.Format("2006-01-02"))

	cutoff := now.AddDate(0, 0, -7).Format("2006-01-02")
	if err := s.Repos.BotLogs.PruneBefore(cutoff); err != nil {
		log.Printf("[tick] prune bot logs: %v", err)
	}
	if s.Repos.VisitLogs != nil {
		if err := s.Repos.VisitLogs.PruneBefore(cutoff); err != nil {
			log.Printf("[tick] prune visit logs: %v", err)
		}
	}
	if s.Repos.WebhookLogs != nil {
		if err := s.Repos.WebhookLogs.PruneBefore(now.AddDate(0, 0, -14)); err != nil {
			log.Printf("[tick] prune webhook logs: %v", err)
		}
	}
}

// RollupDailyStat aggregates VisitLog / BotLog / publish / push metrics for one day.
// Exported for tests and admin tooling.
func (s *Service) RollupDailyStat(day string) { s.rollupDailyStat(day) }

func (s *Service) rollupDailyStat(day string) {
	if s.Repos.DailyStats == nil {
		return
	}
	sites, err := s.Repos.Sites.List()
	if err != nil {
		log.Printf("[tick] daily stat sites: %v", err)
		return
	}
	start, err := time.ParseInLocation("2006-01-02", day, time.Local)
	if err != nil {
		return
	}
	end := start.Add(24 * time.Hour)
	for _, site := range sites {
		uv, _ := s.Repos.VisitLogs.CountUV(site.ID, day)
		pv, _ := s.Repos.VisitLogs.SumHits(site.ID, day)
		botTotal, _ := s.Repos.BotLogs.CountDay(site.ID, day)
		var aiHits int64
		if rows, err := s.Repos.BotLogs.CountDayByBot(site.ID, day); err == nil {
			for _, row := range rows {
				// BotCategory lives in middleware; mirror AI names here to avoid a cycle.
				if isAIBotName(row.Bot) {
					aiHits += row.Count
				}
			}
		}
		published, _ := s.Repos.Articles.CountPublishedSince(site.ID, start)
		// CountPublishedSince is cumulative from start; subtract those after end.
		afterEnd, _ := s.Repos.Articles.CountPublishedSince(site.ID, end)
		dayPublished := published - afterEnd
		if dayPublished < 0 {
			dayPublished = 0
		}
		pushOK, _ := s.Repos.PushLogs.CountSuccessDay(site.ID, day)
		_ = s.Repos.DailyStats.Upsert(&model.DailyStat{
			SiteID:            site.ID,
			Day:               day,
			RealUV:            uv,
			RealPV:            pv,
			BotHits:           botTotal,
			AIBotHits:         aiHits,
			ArticlesPublished: dayPublished,
			PushSuccess:       pushOK,
		})
	}
}

func isAIBotName(name string) bool {
	switch name {
	case "GPTBot", "OAI-SearchBot", "ChatGPT-User", "PerplexityBot", "ClaudeBot",
		"Google-Extended", "Bytespider", "PetalBot", "Applebot-Extended",
		"Meta-ExternalAgent", "Amazonbot", "CCBot", "Cohere", "YouBot",
		"DuckAssistBot", "DeepSeekBot", "Quark":
		return true
	default:
		return false
	}
}
