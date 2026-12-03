// Package model contains the GORM models shared by every layer.
package model

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
)

// ---------- Site ----------

const (
	SiteActive   = "active"
	SiteDisabled = "disabled"
)

type Site struct {
	ID                uint   `gorm:"primaryKey" json:"id"`
	Domain            string `gorm:"size:255;uniqueIndex;not null" json:"domain"`
	Name              string `gorm:"size:255;not null" json:"name"`
	ThemeName         string `gorm:"size:64;not null;default:default" json:"theme_name"`
	TDKTitle          string `gorm:"column:tdk_title;size:255" json:"tdk_title"`
	TDKDescription    string `gorm:"column:tdk_description;size:512" json:"tdk_description"`
	TDKKeywords       string `gorm:"column:tdk_keywords;size:512" json:"tdk_keywords"`
	Language          string `gorm:"size:16;not null;default:en" json:"language"`
	GoogleAnalyticsID string `gorm:"column:google_analytics_id;size:64" json:"google_analytics_id"`
	IndexNowKey       string `gorm:"column:indexnow_key;size:128" json:"indexnow_key"`
	Status            string `gorm:"size:16;not null;default:active;index" json:"status"`
	DailyPublishCount int    `gorm:"not null" json:"daily_publish_count"`
	AutoGenerate      bool   `gorm:"not null" json:"auto_generate"`

	// Search engine push switches (credentials for Google are global settings).
	PushIndexNow bool   `gorm:"not null" json:"push_indexnow"`
	PushGoogle   bool   `gorm:"not null" json:"push_google"`
	PushBaidu    bool   `gorm:"not null" json:"push_baidu"`
	BaiduToken   string `gorm:"size:128" json:"-"` // never serialised in plaintext; API returns has_baidu_token / baidu_token_masked

	// Content generation template (see llm.Profiles) and the search market it targets.
	// New columns stay nullable/defaulted so AutoMigrate works on existing databases.
	PromptProfile string `gorm:"size:64;default:default" json:"prompt_profile"`
	TargetMarket  string `gorm:"size:16" json:"target_market"` // cn | global ("" = derived from language)

	// Site-level call-to-action card injected by the article templates.
	CTATitle      string `gorm:"column:cta_title;size:255" json:"cta_title"`
	CTAButtonText string `gorm:"column:cta_button_text;size:64" json:"cta_button_text"`
	CTAURL        string `gorm:"column:cta_url;size:1024" json:"cta_url"`

	// Ad pixels and verbatim <head> code (analytics / verification tags) for the public pages.
	MetaPixelID    string `gorm:"column:meta_pixel_id;size:32" json:"meta_pixel_id"`
	TikTokPixelID  string `gorm:"column:tiktok_pixel_id;size:64" json:"tiktok_pixel_id"`
	CustomHeadCode string `gorm:"column:custom_head_code;type:text" json:"custom_head_code"`

	// Social distribution: derive a multi-platform pack after publishing and
	// POST article + pack to the webhook (n8n / Make / Zapier / bots).
	AutoSocial bool   `gorm:"not null;default:false" json:"auto_social"`
	WebhookURL string `gorm:"column:webhook_url;size:1024" json:"webhook_url"`
	// WebhookSecret signs deliveries: X-Webhook-Signature: sha256=HMAC-SHA256(secret, body).
	// Never serialised in plaintext; API returns has_webhook_secret / webhook_secret_masked.
	WebhookSecret string `gorm:"column:webhook_secret;size:255" json:"-"`

	// ImageStyle selects the procedural cover preset (see imagegen.Styles).
	// Empty means derive from ThemeName.
	ImageStyle string `gorm:"size:32" json:"image_style"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (s *Site) IsActive() bool { return s.Status == SiteActive }

const (
	MarketCN     = "cn"
	MarketGlobal = "global"
)

// Market returns the configured target market, falling back to the language.
func (s *Site) Market() string {
	if s.TargetMarket == MarketCN || s.TargetMarket == MarketGlobal {
		return s.TargetMarket
	}
	if strings.HasPrefix(strings.ToLower(s.Language), "zh") {
		return MarketCN
	}
	return MarketGlobal
}

// Profile returns the prompt profile id ("default" when unset).
func (s *Site) Profile() string {
	if p := strings.TrimSpace(s.PromptProfile); p != "" {
		return p
	}
	return "default"
}

// ---------- Keyword ----------

const (
	KeywordPending    = "pending"
	KeywordGenerating = "generating"
	KeywordDrafted    = "drafted" // article generated, waiting for scheduled publish
	KeywordPublished  = "published"
	KeywordFailed     = "failed"

	IntentInformational = "informational"
	IntentCommercial    = "commercial"
)

type Keyword struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	SiteID       uint      `gorm:"not null;uniqueIndex:uniq_site_keyword;index:idx_kw_site_status" json:"site_id"`
	Keyword      string    `gorm:"size:255;not null;uniqueIndex:uniq_site_keyword" json:"keyword"`
	Intent       string    `gorm:"size:32;not null;default:informational" json:"intent"`
	ClusterGroup string    `gorm:"size:128;index" json:"cluster_group"`
	Vertical     string    `gorm:"size:32;index" json:"vertical"` // video | drama | comic | news | ""
	Status       string    `gorm:"size:16;not null;default:pending;index:idx_kw_site_status" json:"status"`
	Priority     int       `gorm:"not null;default:0" json:"priority"`
	ErrorMsg     string    `gorm:"size:1024" json:"error_msg"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// ---------- Topic hub ----------

// Topic is a cluster landing page that aggregates articles sharing a cluster_group.
type Topic struct {
	ID              uint      `gorm:"primaryKey" json:"id"`
	SiteID          uint      `gorm:"not null;uniqueIndex:uniq_site_topic_slug;index" json:"site_id"`
	Slug            string    `gorm:"size:255;not null;uniqueIndex:uniq_site_topic_slug" json:"slug"`
	Title           string    `gorm:"size:512;not null" json:"title"`
	ClusterGroup    string    `gorm:"size:128;not null;index" json:"cluster_group"`
	Vertical        string    `gorm:"size:32" json:"vertical"`
	MetaDescription string    `gorm:"size:512" json:"meta_description"`
	Intro           string    `gorm:"type:text" json:"intro"`
	CoverImageURL   string    `gorm:"size:1024" json:"cover_image_url"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

func TopicPath(slug string) string { return "/topic/" + slug }

// ---------- Article ----------

const (
	ArticleDraft     = "draft"
	ArticlePublished = "published"
)

type FAQ struct {
	Question string `json:"question"`
	Answer   string `json:"answer"`
}

// FAQList is stored as a JSON text column (`faq_json`) and serialises as a
// native JSON array in API responses.
type FAQList []FAQ

func (FAQList) GormDataType() string { return "text" }

func (l FAQList) Value() (driver.Value, error) {
	if l == nil {
		return "[]", nil
	}
	b, err := json.Marshal(l)
	if err != nil {
		return nil, err
	}
	return string(b), nil
}

func (l *FAQList) Scan(src any) error {
	var raw []byte
	switch v := src.(type) {
	case nil:
		*l = FAQList{}
		return nil
	case string:
		raw = []byte(v)
	case []byte:
		raw = v
	default:
		return errors.New("faq_json: unsupported scan type")
	}
	if len(raw) == 0 {
		*l = FAQList{}
		return nil
	}
	return json.Unmarshal(raw, l)
}

type Article struct {
	ID              uint       `gorm:"primaryKey" json:"id"`
	SiteID          uint       `gorm:"not null;uniqueIndex:uniq_site_slug;index:idx_art_site_status_pub" json:"site_id"`
	KeywordID       uint       `gorm:"index" json:"keyword_id"`
	Slug            string     `gorm:"size:255;not null;uniqueIndex:uniq_site_slug" json:"slug"`
	Title           string     `gorm:"size:512;not null" json:"title"`
	MetaDescription string     `gorm:"size:512" json:"meta_description"`
	ContentHTML     string     `gorm:"type:text" json:"content_html,omitempty"`
	ContentMarkdown string     `gorm:"type:text" json:"content_markdown,omitempty"`
	CoverImageURL   string     `gorm:"size:1024" json:"cover_image_url"`
	FAQJSON         FAQList    `gorm:"column:faq_json;type:text" json:"faq_json"`
	Status          string     `gorm:"size:16;not null;default:draft;index:idx_art_site_status_pub" json:"status"`
	PublishedAt     *time.Time `gorm:"index:idx_art_site_status_pub" json:"published_at"`

	// Extra taxonomy fields used by the category / tag pages.
	Category string `gorm:"size:128;index" json:"category"`
	Tags     string `gorm:"size:512" json:"tags"` // comma separated

	// Prompt profile the article was generated with, and the structured drama
	// facts extracted by the short-drama profiles (nil for generic articles).
	PromptProfile string     `gorm:"size:64" json:"prompt_profile"`
	Drama         *DramaMeta `gorm:"column:drama_json;type:text;serializer:json" json:"drama,omitempty"`

	// Derived social media copy (nil until generated).
	Social *SocialPack `gorm:"column:social_snippets_json;type:text;serializer:json" json:"social,omitempty"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

const (
	DramaKindSeries = "series" // one title: synopsis / cast / ending explained
	DramaKindList   = "list"   // listicle / ranking / app comparison
)

// DramaMeta is the structured summary used for the drama JSON-LD and the
// theme info boxes.
type DramaMeta struct {
	Kind          string      `json:"kind"`
	Title         string      `json:"title,omitempty"`
	AlternateName string      `json:"alternate_name,omitempty"`
	Genres        []string    `json:"genres,omitempty"`
	Episodes      int         `json:"episodes,omitempty"`
	Cast          []string    `json:"cast,omitempty"`
	Platforms     []string    `json:"platforms,omitempty"`
	Tropes        []string    `json:"tropes,omitempty"`
	Summary       string      `json:"summary,omitempty"`
	Items         []DramaItem `json:"items,omitempty"`
}

type DramaItem struct {
	Title    string `json:"title"`
	Genre    string `json:"genre,omitempty"`
	Platform string `json:"platform,omitempty"`
}

// ---------- Social distribution pack ----------

// SocialPack holds the platform copy derived from one article. CN sites get
// xiaohongshu / douyin_script / zhihu_baijia, global sites get shorts_script /
// reddit_post / pinterest_pin / x_thread. Links are written as the {link}
// placeholder so automations can substitute tracked URLs.
type SocialPack struct {
	Market      string    `json:"market"`
	GeneratedAt time.Time `json:"generated_at"`

	Xiaohongshu  *SocialNote  `json:"xiaohongshu,omitempty"`
	DouyinScript *VideoScript `json:"douyin_script,omitempty"`
	ZhihuBaijia  *SocialNote  `json:"zhihu_baijia,omitempty"`

	ShortsScript *VideoScript  `json:"shorts_script,omitempty"`
	RedditPost   *RedditPost   `json:"reddit_post,omitempty"`
	PinterestPin *PinterestPin `json:"pinterest_pin,omitempty"`
	XThread      []string      `json:"x_thread,omitempty"`
}

// SocialNote is a titled long-form post (Xiaohongshu note, Zhihu / Baijiahao article).
type SocialNote struct {
	Title string   `json:"title"`
	Body  string   `json:"body"`
	Tags  []string `json:"tags,omitempty"`
}

// VideoScript is a 30-45s voice-over: hook (first 3s), body (twist / cliffhanger), ending (CTA).
type VideoScript struct {
	Title    string   `json:"title,omitempty"`
	Hook     string   `json:"hook"`
	Body     string   `json:"body"`
	Ending   string   `json:"ending"`
	Hashtags []string `json:"hashtags,omitempty"`
}

type RedditPost struct {
	Subreddit string `json:"subreddit,omitempty"`
	Title     string `json:"title"`
	Body      string `json:"body"`
}

type PinterestPin struct {
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Keywords    []string `json:"keywords,omitempty"`
}

// ---------- BotLog ----------

type BotLog struct {
	ID         uint      `gorm:"primaryKey" json:"id"`
	SiteID     uint      `gorm:"not null;index:idx_bot_site_day" json:"site_id"`
	Day        string    `gorm:"size:10;not null;index:idx_bot_site_day" json:"day"` // YYYY-MM-DD (server local time)
	Bot        string    `gorm:"size:64;index" json:"bot"`
	UserAgent  string    `gorm:"size:512" json:"user_agent"`
	Path       string    `gorm:"size:1024" json:"path"`
	StatusCode int       `json:"status_code"`
	IP         string    `gorm:"size:64" json:"ip"`
	CreatedAt  time.Time `gorm:"index" json:"created_at"`
}

// ---------- PushLog ----------

type PushLog struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	SiteID    uint      `gorm:"index" json:"site_id"`
	ArticleID uint      `gorm:"index" json:"article_id"`
	Engine    string    `gorm:"size:32" json:"engine"` // indexnow | google | baidu | webhook
	URL       string    `gorm:"size:1024" json:"url"`
	Success   bool      `json:"success"`
	Response  string    `gorm:"size:2048" json:"response"`
	CreatedAt time.Time `json:"created_at"`
}

// ---------- WebhookLog ----------

// WebhookLog records every formal and test webhook delivery for troubleshooting.
type WebhookLog struct {
	ID              uint      `gorm:"primaryKey" json:"id"`
	SiteID          uint      `gorm:"not null;index:idx_wh_site_created" json:"site_id"`
	ArticleID       uint      `gorm:"index" json:"article_id"` // 0 for manual test deliveries
	Event           string    `gorm:"size:64;not null" json:"event"`
	TargetURL       string    `gorm:"size:1024;not null" json:"target_url"`
	StatusCode      int       `json:"status_code"`
	DurationMS      int64     `json:"duration_ms"`
	Attempt         int       `json:"attempt"`
	ErrorMsg        string    `gorm:"size:1024" json:"error_msg"`
	ResponseSnippet string    `gorm:"size:512" json:"response_snippet"`
	CreatedAt       time.Time `gorm:"index:idx_wh_site_created;index" json:"created_at"`
}

// ---------- User / Setting ----------

type User struct {
	ID           uint   `gorm:"primaryKey" json:"id"`
	Username     string `gorm:"size:64;uniqueIndex;not null" json:"username"`
	PasswordHash string `gorm:"size:255;not null" json:"-"`
	// TokenVersion is embedded in every issued JWT. Bumping it (password change,
	// logout) revokes all tokens issued before. Defaults to 0 for existing rows.
	TokenVersion uint      `gorm:"not null;default:0" json:"-"`
	CreatedAt    time.Time `json:"created_at"`
}

// Setting is a generic key/value store for runtime configuration edited from
// the admin dashboard (LLM endpoint, push credentials, ...).
type Setting struct {
	Key       string    `gorm:"primaryKey;size:128" json:"key"`
	Value     string    `gorm:"type:text" json:"value"`
	UpdatedAt time.Time `json:"updated_at"`
}

// VisitLog records non-bot page views for UV/IP estimates on the dashboard.
// uniq_visit enforces one row per site/day/IP hash.
type VisitLog struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	SiteID    uint      `gorm:"not null;uniqueIndex:uniq_visit;index:idx_visit_site_day" json:"site_id"`
	Day       string    `gorm:"size:10;not null;uniqueIndex:uniq_visit;index:idx_visit_site_day" json:"day"`
	IPHash    string    `gorm:"size:64;not null;uniqueIndex:uniq_visit" json:"ip_hash"`
	Hits      int64     `gorm:"not null;default:1" json:"hits"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// DailyStat is a per-site daily rollup used by dashboard trends after raw
// VisitLog / BotLog rows are pruned (retention: 7 days of detail).
type DailyStat struct {
	ID                uint      `gorm:"primaryKey" json:"id"`
	SiteID            uint      `gorm:"not null;uniqueIndex:uniq_daily_stat" json:"site_id"`
	Day               string    `gorm:"size:10;not null;uniqueIndex:uniq_daily_stat;index" json:"day"`
	RealUV            int64     `gorm:"not null;default:0" json:"real_uv"`
	RealPV            int64     `gorm:"not null;default:0" json:"real_pv"`
	BotHits           int64     `gorm:"not null;default:0" json:"bot_hits"`
	AIBotHits         int64     `gorm:"not null;default:0" json:"ai_bot_hits"`
	ArticlesPublished int64     `gorm:"not null;default:0" json:"articles_published"`
	PushSuccess       int64     `gorm:"not null;default:0" json:"push_success"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// AutoMigrate creates / updates every table.
func AutoMigrate(db *gorm.DB) error {
	return db.AutoMigrate(&Site{}, &Keyword{}, &Article{}, &Topic{}, &BotLog{}, &VisitLog{}, &DailyStat{}, &PushLog{}, &WebhookLog{}, &User{}, &Setting{})
}

// ArticlePath is the public URL path of an article (shared by templates, sitemap and internal links).
func ArticlePath(slug string) string { return "/post/" + slug }
