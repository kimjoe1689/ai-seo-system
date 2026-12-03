package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/woo/ai-seo-system/internal/middleware"
	"github.com/woo/ai-seo-system/internal/model"
	"github.com/woo/ai-seo-system/internal/service/llm"
	"github.com/woo/ai-seo-system/internal/service/scheduler"
)

type siteInput struct {
	Domain             string `json:"domain"`
	Name               string `json:"name"`
	ThemeName          string `json:"theme_name"`
	TDKTitle           string `json:"tdk_title"`
	TDKDescription     string `json:"tdk_description"`
	TDKKeywords        string `json:"tdk_keywords"`
	Language           string `json:"language"`
	GoogleAnalyticsID  string `json:"google_analytics_id"`
	IndexNowKey        string `json:"indexnow_key"`
	Status             string `json:"status"`
	DailyPublishCount  *int   `json:"daily_publish_count"`
	AutoGenerate       *bool  `json:"auto_generate"`
	PushIndexNow       *bool  `json:"push_indexnow"`
	PushGoogle         *bool  `json:"push_google"`
	PushBaidu          *bool  `json:"push_baidu"`
	BaiduToken         string `json:"baidu_token"`
	ClearBaiduToken    bool   `json:"clear_baidu_token"`
	PromptProfile      string `json:"prompt_profile"`
	TargetMarket       string `json:"target_market"`
	CTATitle           string `json:"cta_title"`
	CTAButtonText      string `json:"cta_button_text"`
	CTAURL             string `json:"cta_url"`
	MetaPixelID        string `json:"meta_pixel_id"`
	TikTokPixelID      string `json:"tiktok_pixel_id"`
	CustomHeadCode     string `json:"custom_head_code"`
	WebhookURL         string `json:"webhook_url"`
	WebhookSecret      string `json:"webhook_secret"`
	ClearWebhookSecret bool   `json:"clear_webhook_secret"`
	AutoSocial         *bool  `json:"auto_social"`
	ImageStyle         string `json:"image_style"`
}

// siteResponse is the redacted JSON view returned by site APIs. Plaintext
// secrets (baidu_token, webhook_secret) are never returned.
type siteResponse struct {
	model.Site
	HasBaiduToken       bool   `json:"has_baidu_token"`
	BaiduTokenMasked    string `json:"baidu_token_masked"`
	HasWebhookSecret    bool   `json:"has_webhook_secret"`
	WebhookSecretMasked string `json:"webhook_secret_masked"`
}

func redactSite(s model.Site) siteResponse {
	return siteResponse{
		Site:                s,
		HasBaiduToken:       s.BaiduToken != "",
		BaiduTokenMasked:    maskKey(s.BaiduToken),
		HasWebhookSecret:    s.WebhookSecret != "",
		WebhookSecretMasked: maskKey(s.WebhookSecret),
	}
}

const (
	maxCustomHeadCode = 20000
	maxWebhookSecret  = 255
)

var (
	// Pixel IDs end up inside inline <script>, so only their documented formats are accepted.
	metaPixelRe   = regexp.MustCompile(`^[0-9]{5,20}$`)
	tiktokPixelRe = regexp.MustCompile(`^[A-Z0-9]{8,32}$`)
)

// validCTAURL accepts absolute http(s) URLs only.
func validCTAURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// cleanDomain accepts "https://Example.com/path", "example.com:8080", ...
// and returns the bare lower-case host.
func cleanDomain(s string) string {
	s = strings.TrimSpace(s)
	for _, p := range []string{"https://", "http://", "//"} {
		s = strings.TrimPrefix(s, p)
	}
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	return middleware.NormalizeHost(s)
}

func randomKey() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (h *Handler) themeExists(name string) bool {
	names, err := h.themes.ThemeNames()
	if err != nil {
		return true
	}
	for _, n := range names {
		if n == name {
			return true
		}
	}
	return false
}

// apply copies the input onto a site and validates it.
func (h *Handler) applySite(s *model.Site, in *siteInput) string {
	if d := cleanDomain(in.Domain); d != "" {
		s.Domain = d
	}
	if s.Domain == "" {
		return "domain is required"
	}
	if strings.TrimSpace(in.Name) != "" {
		s.Name = strings.TrimSpace(in.Name)
	}
	if s.Name == "" {
		s.Name = s.Domain
	}
	if in.ThemeName != "" {
		if !h.themeExists(in.ThemeName) {
			return "unknown theme: " + in.ThemeName
		}
		s.ThemeName = in.ThemeName
	}
	if s.ThemeName == "" {
		s.ThemeName = h.cfg.DefaultTheme
	}
	s.TDKTitle = strings.TrimSpace(in.TDKTitle)
	s.TDKDescription = strings.TrimSpace(in.TDKDescription)
	s.TDKKeywords = strings.TrimSpace(in.TDKKeywords)
	if l := strings.TrimSpace(in.Language); l != "" {
		s.Language = l
	}
	if s.Language == "" {
		s.Language = "en"
	}
	s.GoogleAnalyticsID = strings.TrimSpace(in.GoogleAnalyticsID)
	if k := strings.TrimSpace(in.IndexNowKey); k != "" {
		s.IndexNowKey = k
	}
	if s.IndexNowKey == "" {
		s.IndexNowKey = randomKey()
	}
	switch in.Status {
	case "":
	case model.SiteActive, model.SiteDisabled:
		s.Status = in.Status
	default:
		return "status must be active or disabled"
	}
	if s.Status == "" {
		s.Status = model.SiteActive
	}
	if in.DailyPublishCount != nil {
		if *in.DailyPublishCount < 0 || *in.DailyPublishCount > 500 {
			return "daily_publish_count must be between 0 and 500"
		}
		s.DailyPublishCount = *in.DailyPublishCount
	}
	if in.AutoGenerate != nil {
		s.AutoGenerate = *in.AutoGenerate
	}
	if in.PushIndexNow != nil {
		s.PushIndexNow = *in.PushIndexNow
	}
	if in.PushGoogle != nil {
		s.PushGoogle = *in.PushGoogle
	}
	if in.PushBaidu != nil {
		s.PushBaidu = *in.PushBaidu
	}
	if in.ClearBaiduToken {
		s.BaiduToken = ""
	} else if v := strings.TrimSpace(in.BaiduToken); v != "" && !isMaskedSecret(v, s.BaiduToken) {
		s.BaiduToken = v
	}

	if p := strings.TrimSpace(in.PromptProfile); p != "" {
		if !llm.IsProfile(p) {
			return "unknown prompt_profile: " + p
		}
		s.PromptProfile = p
	}
	if s.PromptProfile == "" {
		s.PromptProfile = llm.ProfileDefault
	}
	switch m := strings.TrimSpace(in.TargetMarket); m {
	case "":
		if s.TargetMarket == "" {
			// Drama profiles imply their market; otherwise derive it from the language.
			if pm := llm.GetProfile(s.PromptProfile).Market; pm != "" {
				s.TargetMarket = pm
			} else {
				s.TargetMarket = s.Market()
			}
		}
	case model.MarketCN, model.MarketGlobal:
		s.TargetMarket = m
	default:
		return "target_market must be cn or global"
	}

	s.CTATitle = strings.TrimSpace(in.CTATitle)
	s.CTAButtonText = strings.TrimSpace(in.CTAButtonText)
	s.CTAURL = strings.TrimSpace(in.CTAURL)
	if s.CTAURL != "" && !validCTAURL(s.CTAURL) {
		return "cta_url must be an absolute http(s) URL"
	}

	s.MetaPixelID = strings.TrimSpace(in.MetaPixelID)
	if s.MetaPixelID != "" && !metaPixelRe.MatchString(s.MetaPixelID) {
		return "meta_pixel_id must be the numeric Meta (Facebook) pixel ID"
	}
	s.TikTokPixelID = strings.ToUpper(strings.TrimSpace(in.TikTokPixelID))
	if s.TikTokPixelID != "" && !tiktokPixelRe.MatchString(s.TikTokPixelID) {
		return "tiktok_pixel_id must be the alphanumeric TikTok pixel ID"
	}
	s.CustomHeadCode = strings.TrimSpace(in.CustomHeadCode)
	if len(s.CustomHeadCode) > maxCustomHeadCode {
		return "custom_head_code is too long (max 20000 bytes)"
	}
	s.WebhookURL = strings.TrimSpace(in.WebhookURL)
	if s.WebhookURL != "" && !validCTAURL(s.WebhookURL) {
		return "webhook_url must be an absolute http(s) URL"
	}
	if in.ClearWebhookSecret {
		s.WebhookSecret = ""
	} else if v := strings.TrimSpace(in.WebhookSecret); v != "" && !isMaskedSecret(v, s.WebhookSecret) {
		if len(v) > maxWebhookSecret {
			return "webhook_secret is too long (max 255 bytes)"
		}
		s.WebhookSecret = v
	}
	if in.AutoSocial != nil {
		s.AutoSocial = *in.AutoSocial
	}
	if in.ImageStyle != "" {
		s.ImageStyle = strings.TrimSpace(in.ImageStyle)
	}
	return ""
}

func (h *Handler) flushSiteCaches(siteID uint) {
	h.cache.DeletePrefix(middleware.HostCachePrefix)
	h.svc.InvalidateSite(siteID)
}

// PromptProfiles lists the content generation templates for the site form.
func (h *Handler) PromptProfiles(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"items": llm.Profiles()})
}

func (h *Handler) ListSites(c *gin.Context) {
	sites, err := h.repos.Sites.List()
	if err != nil {
		serverError(c, err)
		return
	}
	out := make([]siteResponse, len(sites))
	for i, s := range sites {
		out[i] = redactSite(s)
	}
	c.JSON(http.StatusOK, gin.H{"items": out})
}

func (h *Handler) GetSite(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	s, err := h.repos.Sites.Get(id)
	if err != nil {
		dbError(c, err)
		return
	}
	c.JSON(http.StatusOK, redactSite(*s))
}

func (h *Handler) CreateSite(c *gin.Context) {
	var in siteInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, "invalid request body")
		return
	}
	// Sensible defaults for a brand-new site.
	s := &model.Site{DailyPublishCount: 3, AutoGenerate: true, PushIndexNow: true}
	if msg := h.applySite(s, &in); msg != "" {
		fail(c, http.StatusBadRequest, msg)
		return
	}
	if err := h.repos.Sites.Create(s); err != nil {
		dbError(c, err)
		return
	}
	h.flushSiteCaches(s.ID)
	c.JSON(http.StatusCreated, redactSite(*s))
}

func (h *Handler) UpdateSite(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	var in siteInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, "invalid request body")
		return
	}
	s, err := h.repos.Sites.Get(id)
	if err != nil {
		dbError(c, err)
		return
	}
	if msg := h.applySite(s, &in); msg != "" {
		fail(c, http.StatusBadRequest, msg)
		return
	}
	if err := h.repos.Sites.Save(s); err != nil {
		dbError(c, err)
		return
	}
	h.flushSiteCaches(s.ID)
	c.JSON(http.StatusOK, redactSite(*s))
}

// TestWebhook sends a sample article.published event ("test": true) to the
// site's webhook and reports what the receiver answered. The edit form may
// pass its unsaved webhook_url / webhook_secret; an empty secret falls back
// to the stored webhook_secret unless clear_webhook_secret is true.
func (h *Handler) TestWebhook(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	var in struct {
		WebhookURL         *string `json:"webhook_url"`
		WebhookSecret      *string `json:"webhook_secret"`
		ClearWebhookSecret bool    `json:"clear_webhook_secret"`
	}
	if err := c.ShouldBindJSON(&in); err != nil && !errors.Is(err, io.EOF) {
		fail(c, http.StatusBadRequest, "invalid request body")
		return
	}
	site, err := h.repos.Sites.Get(id)
	if err != nil {
		dbError(c, err)
		return
	}
	target := scheduler.WebhookTarget{URL: site.WebhookURL, Secret: site.WebhookSecret}
	if in.WebhookURL != nil {
		target.URL = strings.TrimSpace(*in.WebhookURL)
	}
	if in.ClearWebhookSecret {
		target.Secret = ""
	} else if in.WebhookSecret != nil {
		if v := strings.TrimSpace(*in.WebhookSecret); v != "" && !isMaskedSecret(v, site.WebhookSecret) {
			target.Secret = v
		}
	}
	switch {
	case target.URL == "":
		fail(c, http.StatusBadRequest, "webhook_url is not configured")
		return
	case !validCTAURL(target.URL):
		fail(c, http.StatusBadRequest, "webhook_url must be an absolute http(s) URL")
		return
	case len(target.Secret) > maxWebhookSecret:
		fail(c, http.StatusBadRequest, "webhook_secret is too long (max 255 bytes)")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), scheduler.WebhookTimeout+5*time.Second)
	defer cancel()
	c.JSON(http.StatusOK, h.svc.TestWebhook(ctx, site, target))
}

// ListWebhookLogs returns the latest 50 webhook delivery logs for one site.
func (h *Handler) ListWebhookLogs(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	if _, err := h.repos.Sites.Get(id); err != nil {
		dbError(c, err)
		return
	}
	logs, err := h.repos.WebhookLogs.ListBySite(id, 50)
	if err != nil {
		serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": logs})
}

// PushSiteURLs queues a batch re-push of articles + topic hubs from the last 24h
// that were never pushed successfully or whose last push failed.
func (h *Handler) PushSiteURLs(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	if _, err := h.repos.Sites.Get(id); err != nil {
		dbError(c, err)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Minute)
	defer cancel()
	articles, topics, err := h.svc.PushRecentURLs(ctx, id)
	if err != nil {
		serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"ok":              true,
		"articles_queued": articles,
		"topics_pushed":   topics,
	})
}

// BackfillSiteCovers asynchronously generates covers for published articles missing one.
func (h *Handler) BackfillSiteCovers(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	if _, err := h.repos.Sites.Get(id); err != nil {
		dbError(c, err)
		return
	}
	go func(siteID uint) {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		n, err := h.svc.BackfillCovers(ctx, siteID)
		if err != nil {
			log.Printf("[backfill-covers] site %d: %v", siteID, err)
			return
		}
		log.Printf("[backfill-covers] site %d filled %d covers", siteID, n)
	}(id)
	c.JSON(http.StatusAccepted, gin.H{"started": true})
}

// RetryFailedKeywords resets failed keywords of a site to pending.
func (h *Handler) RetryFailedKeywords(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	if _, err := h.repos.Sites.Get(id); err != nil {
		dbError(c, err)
		return
	}
	n, err := h.svc.RetryFailedKeywords(id)
	if err != nil {
		serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "reset": n})
}

func (h *Handler) DeleteSite(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	if err := h.repos.Sites.Delete(id); err != nil {
		dbError(c, err)
		return
	}
	h.flushSiteCaches(id)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}
