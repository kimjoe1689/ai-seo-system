package scheduler

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/woo/ai-seo-system/internal/model"
	"github.com/woo/ai-seo-system/internal/service/llm"
)

// Webhook events.
const (
	EventArticlePublished = "article.published" // sent on publish when no social pack is being generated
	EventSocialGenerated  = "social.generated"  // sent when a live article got a (new) social pack
)

// Webhook headers.
const (
	HeaderWebhookSignature = "X-Webhook-Signature" // sha256=<hex HMAC-SHA256 of the raw body>
	HeaderWebhookEvent     = "X-AISEO-Event"
	HeaderWebhookDelivery  = "X-AISEO-Delivery" // same value on every retry of one delivery
)

type webhookSite struct {
	ID           uint   `json:"id"`
	Domain       string `json:"domain"`
	Name         string `json:"name"`
	TargetMarket string `json:"target_market"`
	Language     string `json:"language"`
}

type webhookArticle struct {
	ID              uint             `json:"id"`
	Title           string           `json:"title"`
	Slug            string           `json:"slug"`
	URL             string           `json:"url"`
	MetaDescription string           `json:"meta_description"`
	CoverImageURL   string           `json:"cover_image_url"`
	PublishedAt     *string          `json:"published_at"`
	Category        string           `json:"category"`
	Tags            []string         `json:"tags"`
	Drama           *model.DramaMeta `json:"drama,omitempty"`
}

// SocialSnippets is the flat, ready-to-post text per platform. Every key is
// always present (empty for the other market) so automations see one schema.
type SocialSnippets struct {
	Xiaohongshu  string   `json:"xiaohongshu"`
	DouyinScript string   `json:"douyin_script"`
	ZhihuBaijia  string   `json:"zhihu_baijia"`
	ShortsScript string   `json:"shorts_script"`
	RedditPost   string   `json:"reddit_post"`
	PinterestPin string   `json:"pinterest_pin"`
	XThread      []string `json:"x_thread"`
}

// WebhookPayload is the JSON body POSTed to Site.WebhookURL.
type WebhookPayload struct {
	Event          string         `json:"event"`
	Timestamp      string         `json:"timestamp"`
	Test           bool           `json:"test,omitempty"`
	Site           webhookSite    `json:"site"`
	Article        webhookArticle `json:"article"`
	SocialSnippets SocialSnippets `json:"social_snippets"`
	// SocialPack keeps the structured fields (e.g. Reddit title vs body) for
	// automations that post through platform APIs.
	SocialPack *model.SocialPack `json:"social_pack"`
}

func rfc3339(t time.Time) string { return t.UTC().Truncate(time.Second).Format(time.RFC3339) }

func buildWebhookPayload(event string, site *model.Site, art *model.Article, articleURL string) WebhookPayload {
	tags := []string{}
	for _, t := range strings.Split(art.Tags, ",") {
		if t = strings.TrimSpace(t); t != "" {
			tags = append(tags, t)
		}
	}
	var published *string
	if art.PublishedAt != nil {
		s := rfc3339(*art.PublishedAt)
		published = &s
	}
	pack := fillLinks(art.Social, articleURL)
	return WebhookPayload{
		Event:     event,
		Timestamp: rfc3339(time.Now()),
		Site: webhookSite{
			ID: site.ID, Domain: site.Domain, Name: site.Name, TargetMarket: site.Market(), Language: site.Language,
		},
		Article: webhookArticle{
			ID: art.ID, Title: art.Title, Slug: art.Slug, URL: articleURL, MetaDescription: art.MetaDescription,
			CoverImageURL: art.CoverImageURL, PublishedAt: published, Category: art.Category, Tags: tags, Drama: art.Drama,
		},
		SocialSnippets: flattenSocial(pack),
		SocialPack:     pack,
	}
}

// BuildTestWebhookPayload returns a sample article.published event ("test":
// true) for the site, so receivers can be wired up before any article exists.
func BuildTestWebhookPayload(site *model.Site, baseURL string) WebhookPayload {
	now := time.Now()
	art := &model.Article{Slug: "webhook-test", PublishedAt: &now}
	if site.Market() == model.MarketCN {
		art.Title = "【测试】AI SEO Webhook 联调消息"
		art.MetaDescription = "这是后台“发送测试”按钮发出的模拟推送，可以忽略。"
		art.Category, art.Tags = "测试", "测试,webhook"
		art.Social = &model.SocialPack{
			Market: model.MarketCN, GeneratedAt: now,
			Xiaohongshu: &model.SocialNote{Title: "🔥 测试笔记标题", Body: "✨ 这是小红书正文示例\n\n👉 全文：{link}",
				Tags: []string{"#测试", "#短剧推荐"}},
			DouyinScript: &model.VideoScript{Hook: "前三秒钩子示例", Body: "中段反转示例", Ending: "结尾悬念：评论区说说你的猜测"},
			ZhihuBaijia:  &model.SocialNote{Title: "知乎 / 百家号示例标题", Body: "正文示例。原文：{link}"},
		}
	} else {
		art.Title = "[TEST] AI SEO webhook check"
		art.MetaDescription = "Sample delivery sent by the admin \"test webhook\" button. Safe to ignore."
		art.Category, art.Tags = "test", "test,webhook"
		art.Social = &model.SocialPack{
			Market: model.MarketGlobal, GeneratedAt: now,
			ShortsScript: &model.VideoScript{Hook: "Sample hook", Body: "Sample cliffhanger", Ending: "Sample CTA",
				Hashtags: []string{"#test"}},
			RedditPost:   &model.RedditPost{Subreddit: "r/test", Title: "Sample Reddit title", Body: "Sample body. Source: {link}"},
			PinterestPin: &model.PinterestPin{Title: "Sample pin", Description: "Sample description", Keywords: []string{"test"}},
			XThread:      []string{"[TEST] Sample tweet 1 #test", "Sample tweet 2", "Sample tweet 3 {link}"},
		}
	}
	p := buildWebhookPayload(EventArticlePublished, site, art, baseURL+model.ArticlePath(art.Slug))
	p.Test = true
	return p
}

// fillLinks returns a copy of the pack with the link placeholder replaced by
// the article URL; the stored pack keeps the placeholder.
func fillLinks(pack *model.SocialPack, articleURL string) *model.SocialPack {
	if pack == nil {
		return nil
	}
	raw, err := json.Marshal(pack)
	if err != nil {
		return pack
	}
	quoted, _ := json.Marshal(articleURL)
	raw = bytes.ReplaceAll(raw, []byte(llm.LinkPlaceholder), bytes.Trim(quoted, `"`))
	var out model.SocialPack
	if err := json.Unmarshal(raw, &out); err != nil {
		return pack
	}
	return &out
}

func joinParts(parts ...string) string {
	kept := parts[:0:0]
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, "\n\n")
}

func noteText(n *model.SocialNote) string {
	if n == nil {
		return ""
	}
	return joinParts(n.Title, n.Body, strings.Join(n.Tags, " "))
}

func scriptText(s *model.VideoScript, labels [3]string) string {
	if s == nil {
		return ""
	}
	section := func(label, text string) string {
		if text = strings.TrimSpace(text); text == "" {
			return ""
		}
		return label + "\n" + text
	}
	return joinParts(s.Title, section(labels[0], s.Hook), section(labels[1], s.Body), section(labels[2], s.Ending),
		strings.Join(s.Hashtags, " "))
}

func flattenSocial(p *model.SocialPack) SocialSnippets {
	out := SocialSnippets{XThread: []string{}}
	if p == nil {
		return out
	}
	out.Xiaohongshu = noteText(p.Xiaohongshu)
	out.DouyinScript = scriptText(p.DouyinScript, [3]string{"【前3秒钩子】", "【中段反转】", "【结尾悬念】"})
	out.ZhihuBaijia = noteText(p.ZhihuBaijia)
	out.ShortsScript = scriptText(p.ShortsScript, [3]string{"[Hook]", "[Cliffhanger]", "[CTA]"})
	if r := p.RedditPost; r != nil {
		out.RedditPost = joinParts(r.Title, r.Body)
	}
	if pin := p.PinterestPin; pin != nil {
		out.PinterestPin = joinParts(pin.Title, pin.Description, strings.Join(pin.Keywords, ", "))
	}
	if len(p.XThread) > 0 {
		out.XThread = append(out.XThread, p.XThread...)
	}
	return out
}

// ======================= delivery =======================

// Webhook delivery limits.
const (
	WebhookTimeout     = 10 * time.Second // per attempt, including reading the response
	WebhookConcurrency = 16               // simultaneous outbound requests per process
	maxRetryAfter      = time.Minute
)

// DefaultWebhookBackoff is the wait before each retry: 3 retries, 4 attempts in total.
var DefaultWebhookBackoff = []time.Duration{2 * time.Second, 5 * time.Second, 15 * time.Second}

// WebhookTarget is where (and how) a delivery is sent.
type WebhookTarget struct {
	URL    string
	Secret string
}

// DeliveryResult is the outcome of one delivery (all attempts).
type DeliveryResult struct {
	OK         bool   `json:"ok"`
	StatusCode int    `json:"status_code"` // last HTTP status; 0 when no response was received
	Attempts   int    `json:"attempts"`
	DurationMS int64  `json:"duration_ms"`
	Response   string `json:"response"` // first 512 bytes of the last response body
	Error      string `json:"error,omitempty"`
	Signed     bool   `json:"signed"`
	DeliveryID string `json:"delivery_id"`
}

// Summary is the one-line form stored in the push log.
func (r DeliveryResult) Summary() string {
	out := fmt.Sprintf("%d attempt(s), ", r.Attempts)
	if r.StatusCode > 0 {
		out += "HTTP " + strconv.Itoa(r.StatusCode)
		if r.Response != "" {
			out += " " + r.Response
		}
		return out
	}
	return out + r.Error
}

// WebhookSender POSTs signed JSON events. It shares one pooled HTTP client and
// caps in-flight requests with a semaphore, whichever goroutine calls it.
type WebhookSender struct {
	client  *http.Client
	backoff []time.Duration
	sem     chan struct{}
}

func NewWebhookSender() *WebhookSender {
	return newWebhookSender(WebhookTimeout, DefaultWebhookBackoff, WebhookConcurrency)
}

func newWebhookSender(timeout time.Duration, backoff []time.Duration, concurrency int) *WebhookSender {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.MaxIdleConns = 100
	tr.MaxIdleConnsPerHost = concurrency
	tr.IdleConnTimeout = 90 * time.Second
	tr.ResponseHeaderTimeout = timeout
	return &WebhookSender{
		client: &http.Client{
			Timeout:   timeout,
			Transport: tr,
			// A redirected POST turns into a GET without the body; report it instead.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		backoff: backoff,
		sem:     make(chan struct{}, concurrency),
	}
}

// Sign returns the X-Webhook-Signature header value for a raw request body.
func Sign(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// EncodePayload is the exact byte sequence that is sent (and signed).
func EncodePayload(p WebhookPayload) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false) // keep <, > and & literal: receivers can re-serialise the parsed body
	if err := enc.Encode(p); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// Send delivers an event, retrying timeouts, network errors, 5xx, 408, 425 and
// 429 with the configured backoff. Other 4xx/3xx answers are final.
func (w *WebhookSender) Send(ctx context.Context, t WebhookTarget, p WebhookPayload) DeliveryResult {
	return w.deliver(ctx, t, p, len(w.backoff))
}

// SendOnce makes a single attempt (used by the admin "send test" button).
func (w *WebhookSender) SendOnce(ctx context.Context, t WebhookTarget, p WebhookPayload) DeliveryResult {
	return w.deliver(ctx, t, p, 0)
}

func (w *WebhookSender) deliver(ctx context.Context, t WebhookTarget, p WebhookPayload, retries int) (res DeliveryResult) {
	start := time.Now()
	res = DeliveryResult{DeliveryID: newDeliveryID(), Signed: t.Secret != ""}
	defer func() { res.DurationMS = time.Since(start).Milliseconds() }()

	body, err := EncodePayload(p)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	for attempt := 0; ; attempt++ {
		res.Attempts = attempt + 1
		retry, wait := w.attempt(ctx, t, p.Event, res.DeliveryID, body, &res)
		if res.OK || !retry || attempt >= retries {
			return res
		}
		if d := w.backoff[attempt]; d > wait {
			wait = d
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			res.Error = "gave up: " + ctx.Err().Error()
			return res
		case <-timer.C:
		}
	}
}

// attempt performs one POST. It reports whether a retry may help and any
// delay the receiver asked for (Retry-After, in seconds).
func (w *WebhookSender) attempt(ctx context.Context, t WebhookTarget, event, delivery string, body []byte, res *DeliveryResult) (bool, time.Duration) {
	select {
	case w.sem <- struct{}{}:
	case <-ctx.Done():
		res.Error = ctx.Err().Error()
		return false, 0
	}
	defer func() { <-w.sem }()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.URL, bytes.NewReader(body))
	if err != nil {
		res.Error = err.Error()
		return false, 0
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("User-Agent", "ai-seo-system-webhook/1.1")
	req.Header.Set(HeaderWebhookEvent, event)
	req.Header.Set(HeaderWebhookDelivery, delivery)
	if t.Secret != "" {
		req.Header.Set(HeaderWebhookSignature, Sign(t.Secret, body))
	}

	resp, err := w.client.Do(req)
	if err != nil {
		res.StatusCode, res.Response, res.Error = 0, "", err.Error()
		return ctx.Err() == nil, 0
	}
	defer resp.Body.Close()
	snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10)) // drain so the connection is reused

	res.StatusCode = resp.StatusCode
	res.Response = strings.ToValidUTF8(strings.TrimSpace(string(snippet)), "")
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		res.OK, res.Error = true, ""
		return false, 0
	}
	res.Error = "receiver answered HTTP " + strconv.Itoa(resp.StatusCode)
	switch resp.StatusCode {
	case http.StatusRequestTimeout, http.StatusTooEarly, http.StatusTooManyRequests:
		return true, retryAfter(resp.Header.Get("Retry-After"))
	}
	return resp.StatusCode >= 500, retryAfter(resp.Header.Get("Retry-After"))
}

func retryAfter(v string) time.Duration {
	secs, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || secs <= 0 {
		return 0
	}
	if d := time.Duration(secs) * time.Second; d < maxRetryAfter {
		return d
	}
	return maxRetryAfter
}

func newDeliveryID() string {
	id := make([]byte, 8)
	_, _ = rand.Read(id)
	return hex.EncodeToString(id)
}
