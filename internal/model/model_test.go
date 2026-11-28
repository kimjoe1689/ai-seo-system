package model

import (
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Exact schemas as they existed before the prompt-profile / CTA / drama columns.
type legacySite struct {
	ID                uint   `gorm:"primaryKey"`
	Domain            string `gorm:"size:255;uniqueIndex;not null"`
	Name              string `gorm:"size:255;not null"`
	ThemeName         string `gorm:"size:64;not null;default:default"`
	TDKTitle          string `gorm:"column:tdk_title;size:255"`
	TDKDescription    string `gorm:"column:tdk_description;size:512"`
	TDKKeywords       string `gorm:"column:tdk_keywords;size:512"`
	Language          string `gorm:"size:16;not null;default:en"`
	GoogleAnalyticsID string `gorm:"column:google_analytics_id;size:64"`
	IndexNowKey       string `gorm:"column:indexnow_key;size:128"`
	Status            string `gorm:"size:16;not null;default:active;index"`
	DailyPublishCount int    `gorm:"not null"`
	AutoGenerate      bool   `gorm:"not null"`
	PushIndexNow      bool   `gorm:"not null"`
	PushGoogle        bool   `gorm:"not null"`
	PushBaidu         bool   `gorm:"not null"`
	BaiduToken        string `gorm:"size:128"`
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

func (legacySite) TableName() string { return "sites" }

type legacyArticle struct {
	ID              uint       `gorm:"primaryKey"`
	SiteID          uint       `gorm:"not null;uniqueIndex:uniq_site_slug;index:idx_art_site_status_pub"`
	KeywordID       uint       `gorm:"index"`
	Slug            string     `gorm:"size:255;not null;uniqueIndex:uniq_site_slug"`
	Title           string     `gorm:"size:512;not null"`
	MetaDescription string     `gorm:"size:512"`
	ContentHTML     string     `gorm:"type:text"`
	ContentMarkdown string     `gorm:"type:text"`
	CoverImageURL   string     `gorm:"size:1024"`
	FAQJSON         FAQList    `gorm:"column:faq_json;type:text"`
	Status          string     `gorm:"size:16;not null;default:draft;index:idx_art_site_status_pub"`
	PublishedAt     *time.Time `gorm:"index:idx_art_site_status_pub"`
	Category        string     `gorm:"size:128;index"`
	Tags            string     `gorm:"size:512"`
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

func (legacyArticle) TableName() string { return "articles" }

func TestAutoMigrateKeepsLegacyRows(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)

	if err := db.AutoMigrate(&legacySite{}, &legacyArticle{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&legacySite{Domain: "old.cn", Name: "Old", Language: "zh-CN", DailyPublishCount: 2}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&legacyArticle{SiteID: 1, Slug: "a", Title: "A", Status: ArticlePublished}).Error; err != nil {
		t.Fatal(err)
	}

	if err := AutoMigrate(db); err != nil {
		t.Fatalf("migrate legacy db: %v", err)
	}

	var s Site
	if err := db.First(&s, 1).Error; err != nil {
		t.Fatal(err)
	}
	if s.Domain != "old.cn" || s.DailyPublishCount != 2 {
		t.Fatalf("legacy site data lost: %+v", s)
	}
	if s.Profile() != "default" || s.Market() != MarketCN || s.CTAURL != "" {
		t.Errorf("defaults for legacy row: profile=%q market=%q cta=%q", s.Profile(), s.Market(), s.CTAURL)
	}

	var a Article
	if err := db.First(&a, 1).Error; err != nil {
		t.Fatal(err)
	}
	if a.Drama != nil || a.Title != "A" {
		t.Errorf("legacy article: %+v", a)
	}

	// The drama facts round-trip through the JSON text column.
	a.Drama = &DramaMeta{Kind: DramaKindSeries, Title: "T", Genres: []string{"Romance"}, Episodes: 60}
	if err := db.Save(&a).Error; err != nil {
		t.Fatal(err)
	}
	var b Article
	if err := db.First(&b, 1).Error; err != nil {
		t.Fatal(err)
	}
	if b.Drama == nil || b.Drama.Title != "T" || b.Drama.Episodes != 60 || b.Drama.Genres[0] != "Romance" {
		t.Errorf("drama round trip: %+v", b.Drama)
	}
	if b.Social != nil || s.AutoSocial || s.WebhookURL != "" || s.MetaPixelID != "" {
		t.Errorf("legacy rows should have empty distribution fields: %+v / %+v", b.Social, s)
	}

	// The social pack round-trips too, and a column-only update leaves updated_at alone.
	before := b.UpdatedAt
	pack := &SocialPack{Market: MarketCN, Xiaohongshu: &SocialNote{Title: "标题", Body: "正文", Tags: []string{"#短剧"}}, XThread: []string{"1/3"}}
	if err := db.Model(&Article{ID: b.ID}).Select("social_snippets_json").UpdateColumns(&Article{Social: pack}).Error; err != nil {
		t.Fatal(err)
	}
	var c Article
	if err := db.First(&c, 1).Error; err != nil {
		t.Fatal(err)
	}
	if c.Social == nil || c.Social.Xiaohongshu.Title != "标题" || c.Social.XThread[0] != "1/3" || !c.UpdatedAt.Equal(before) {
		t.Errorf("social round trip: %+v (updated_at %v -> %v)", c.Social, before, c.UpdatedAt)
	}

	// New sites get the column default too.
	n := Site{Domain: "new.com", Name: "New", Language: "en"}
	if err := db.Create(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n.PromptProfile != "default" || n.Market() != MarketGlobal {
		t.Errorf("new site defaults: %q %q", n.PromptProfile, n.Market())
	}
}
