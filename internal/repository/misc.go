package repository

import (
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/woo/ai-seo-system/internal/model"
)

// ---------- DailyStat ----------

type DailyStatRepo struct{ db *gorm.DB }

func (r *DailyStatRepo) Upsert(s *model.DailyStat) error {
	now := time.Now()
	s.UpdatedAt = now
	if s.CreatedAt.IsZero() {
		s.CreatedAt = now
	}
	return r.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "site_id"}, {Name: "day"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"real_uv", "real_pv", "bot_hits", "ai_bot_hits",
			"articles_published", "push_success", "updated_at",
		}),
	}).Create(s).Error
}

func (r *DailyStatRepo) List(siteID uint, fromDay string) ([]model.DailyStat, error) {
	var out []model.DailyStat
	q := r.db.Where("day >= ?", fromDay).Order("day ASC")
	if siteID > 0 {
		q = q.Where("site_id = ?", siteID)
	}
	err := q.Find(&out).Error
	return out, err
}

func (r *DailyStatRepo) Get(siteID uint, day string) (*model.DailyStat, error) {
	var s model.DailyStat
	if err := r.db.Where("site_id = ? AND day = ?", siteID, day).First(&s).Error; err != nil {
		return nil, err
	}
	return &s, nil
}

// ---------- BotLog ----------

type BotLogRepo struct{ db *gorm.DB }

func (r *BotLogRepo) CreateBatch(logs []model.BotLog) error {
	if len(logs) == 0 {
		return nil
	}
	return r.db.CreateInBatches(&logs, 100).Error
}

type TrendRow struct {
	Day   string `json:"day"`
	Bot   string `json:"bot"`
	Count int64  `json:"count"`
}

// Trend returns crawl counts per day and bot since fromDay (YYYY-MM-DD).
func (r *BotLogRepo) Trend(siteID uint, fromDay string) ([]TrendRow, error) {
	var rows []TrendRow
	q := r.db.Model(&model.BotLog{}).
		Select("day, bot, COUNT(*) AS count").
		Where("day >= ?", fromDay).
		Group("day, bot").Order("day ASC")
	if siteID > 0 {
		q = q.Where("site_id = ?", siteID)
	}
	err := q.Scan(&rows).Error
	return rows, err
}

type TopPageRow struct {
	SiteID uint   `json:"site_id"`
	Path   string `json:"path"`
	Count  int64  `json:"count"`
	Last   string `json:"last_crawled"`
}

func (r *BotLogRepo) TopPages(siteID uint, fromDay string, limit int) ([]TopPageRow, error) {
	var rows []TopPageRow
	q := r.db.Model(&model.BotLog{}).
		Select("site_id, path, COUNT(*) AS count, MAX(day) AS last").
		Where("day >= ?", fromDay).
		Group("site_id, path").Order("count DESC").Limit(limit)
	if siteID > 0 {
		q = q.Where("site_id = ?", siteID)
	}
	err := q.Scan(&rows).Error
	return rows, err
}

type BotCount struct {
	Bot   string `json:"bot"`
	Count int64  `json:"count"`
}

// CountDayByBot returns the crawl counts of one day grouped by bot.
func (r *BotLogRepo) CountDayByBot(siteID uint, day string) ([]BotCount, error) {
	var rows []BotCount
	q := r.db.Model(&model.BotLog{}).Select("bot, COUNT(*) AS count").Where("day = ?", day).Group("bot")
	if siteID > 0 {
		q = q.Where("site_id = ?", siteID)
	}
	err := q.Scan(&rows).Error
	return rows, err
}

func (r *BotLogRepo) CountDay(siteID uint, day string) (int64, error) {
	var n int64
	q := r.db.Model(&model.BotLog{}).Where("day = ?", day)
	if siteID > 0 {
		q = q.Where("site_id = ?", siteID)
	}
	err := q.Count(&n).Error
	return n, err
}

func (r *BotLogRepo) Recent(siteID uint, limit int) ([]model.BotLog, error) {
	var out []model.BotLog
	q := r.db.Order("id DESC").Limit(limit)
	if siteID > 0 {
		q = q.Where("site_id = ?", siteID)
	}
	err := q.Find(&out).Error
	return out, err
}

// PruneBefore deletes logs older than the given day to keep the table small.
func (r *BotLogRepo) PruneBefore(day string) error {
	return r.db.Where("day < ?", day).Delete(&model.BotLog{}).Error
}

// ---------- PushLog ----------

type PushLogRepo struct{ db *gorm.DB }

func (r *PushLogRepo) Create(l *model.PushLog) error { return r.db.Create(l).Error }

func (r *PushLogRepo) List(siteID, articleID uint, limit int) ([]model.PushLog, error) {
	var out []model.PushLog
	q := r.db.Order("id DESC").Limit(limit)
	if siteID > 0 {
		q = q.Where("site_id = ?", siteID)
	}
	if articleID > 0 {
		q = q.Where("article_id = ?", articleID)
	}
	err := q.Find(&out).Error
	return out, err
}

// SuccessRate returns push success ratio since cutoff (0..1) and totals.
func (r *PushLogRepo) SuccessRate(siteID uint, since time.Time) (rate float64, ok, total int64) {
	q := r.db.Model(&model.PushLog{}).Where("created_at >= ? AND engine <> ?", since, "webhook")
	if siteID > 0 {
		q = q.Where("site_id = ?", siteID)
	}
	_ = q.Count(&total).Error
	if total == 0 {
		return 0, 0, 0
	}
	_ = q.Where("success = ?", true).Count(&ok).Error
	return float64(ok) / float64(total), ok, total
}

// CountSuccessDay counts successful non-webhook pushes for a site on a calendar day.
func (r *PushLogRepo) CountSuccessDay(siteID uint, day string) (int64, error) {
	start, err := time.ParseInLocation("2006-01-02", day, time.Local)
	if err != nil {
		return 0, err
	}
	end := start.Add(24 * time.Hour)
	var n int64
	q := r.db.Model(&model.PushLog{}).
		Where("success = ? AND engine <> ? AND created_at >= ? AND created_at < ?", true, "webhook", start, end)
	if siteID > 0 {
		q = q.Where("site_id = ?", siteID)
	}
	err = q.Count(&n).Error
	return n, err
}

// ---------- VisitLog ----------

type VisitLogRepo struct{ db *gorm.DB }

// Touch upserts a unique visitor for site/day/ip and increments hits.
func (r *VisitLogRepo) Touch(siteID uint, day, ipHash string) error {
	return r.TouchBatch([]VisitTouch{{SiteID: siteID, Day: day, IPHash: ipHash, Hits: 1}})
}

// VisitTouch is one aggregated UV write for TouchBatch.
type VisitTouch struct {
	SiteID uint
	Day    string
	IPHash string
	Hits   int64
}

// TouchBatch upserts many UV hits in one pass (hits are summed into the row).
func (r *VisitLogRepo) TouchBatch(items []VisitTouch) error {
	if len(items) == 0 {
		return nil
	}
	now := time.Now()
	for _, it := range items {
		hits := it.Hits
		if hits <= 0 {
			hits = 1
		}
		if err := r.db.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "site_id"}, {Name: "day"}, {Name: "ip_hash"}},
			DoUpdates: clause.Assignments(map[string]any{"hits": gorm.Expr("hits + ?", hits), "updated_at": now}),
		}).Create(&model.VisitLog{SiteID: it.SiteID, Day: it.Day, IPHash: it.IPHash, Hits: hits, CreatedAt: now, UpdatedAt: now}).Error; err != nil {
			return err
		}
	}
	return nil
}

func (r *VisitLogRepo) CountUV(siteID uint, day string) (int64, error) {
	var n int64
	q := r.db.Model(&model.VisitLog{}).Where("day = ?", day)
	if siteID > 0 {
		q = q.Where("site_id = ?", siteID)
	}
	err := q.Count(&n).Error
	return n, err
}

func (r *VisitLogRepo) SumHits(siteID uint, day string) (int64, error) {
	var n int64
	q := r.db.Model(&model.VisitLog{}).Select("COALESCE(SUM(hits),0)").Where("day = ?", day)
	if siteID > 0 {
		q = q.Where("site_id = ?", siteID)
	}
	err := q.Scan(&n).Error
	return n, err
}

func (r *VisitLogRepo) PruneBefore(day string) error {
	return r.db.Where("day < ?", day).Delete(&model.VisitLog{}).Error
}

// ---------- Topic ----------

type TopicRepo struct{ db *gorm.DB }

func (r *TopicRepo) List(siteID uint) ([]model.Topic, error) {
	var out []model.Topic
	q := r.db.Order("id DESC")
	if siteID > 0 {
		q = q.Where("site_id = ?", siteID)
	}
	err := q.Find(&out).Error
	return out, err
}

func (r *TopicRepo) GetBySlug(siteID uint, slug string) (*model.Topic, error) {
	var t model.Topic
	if err := r.db.Where("site_id = ? AND slug = ?", siteID, slug).First(&t).Error; err != nil {
		return nil, err
	}
	return &t, nil
}

func (r *TopicRepo) GetByCluster(siteID uint, cluster string) (*model.Topic, error) {
	var t model.Topic
	if err := r.db.Where("site_id = ? AND cluster_group = ?", siteID, cluster).First(&t).Error; err != nil {
		return nil, err
	}
	return &t, nil
}

func (r *TopicRepo) Upsert(t *model.Topic) error {
	var existing model.Topic
	err := r.db.Where("site_id = ? AND cluster_group = ?", t.SiteID, t.ClusterGroup).First(&existing).Error
	if err == nil {
		existing.Title = t.Title
		existing.MetaDescription = t.MetaDescription
		existing.Intro = t.Intro
		existing.Vertical = t.Vertical
		if t.CoverImageURL != "" {
			existing.CoverImageURL = t.CoverImageURL
		}
		if t.Slug != "" {
			existing.Slug = t.Slug
		}
		*t = existing
		return r.db.Save(&existing).Error
	}
	return r.db.Create(t).Error
}

func (r *TopicRepo) Count(siteID uint) (int64, error) {
	var n int64
	q := r.db.Model(&model.Topic{})
	if siteID > 0 {
		q = q.Where("site_id = ?", siteID)
	}
	err := q.Count(&n).Error
	return n, err
}

// HotTopic is a topic hub ranked by published article count in its cluster.
type HotTopic struct {
	ID           uint   `json:"id"`
	Slug         string `json:"slug"`
	Title        string `json:"title"`
	ClusterGroup string `json:"cluster_group"`
	Count        int64  `json:"count"`
}

// Hot returns topics with the most published articles (matched by category = cluster_group).
func (r *TopicRepo) Hot(siteID uint, limit int) ([]HotTopic, error) {
	if limit <= 0 {
		limit = 8
	}
	var out []HotTopic
	err := r.db.Raw(`
SELECT t.id, t.slug, t.title, t.cluster_group,
       COALESCE((SELECT COUNT(*) FROM articles a
                 WHERE a.site_id = t.site_id AND a.status = ? AND a.category = t.cluster_group), 0) AS count
FROM topics t
WHERE t.site_id = ?
ORDER BY count DESC, t.id DESC
LIMIT ?`, model.ArticlePublished, siteID, limit).Scan(&out).Error
	return out, err
}

// UpdatedSince returns topics whose updated_at is on/after since.
func (r *TopicRepo) UpdatedSince(siteID uint, since time.Time) ([]model.Topic, error) {
	var out []model.Topic
	err := r.db.Where("site_id = ? AND updated_at >= ?", siteID, since).Order("updated_at DESC").Find(&out).Error
	return out, err
}

// ---------- WebhookLog ----------

type WebhookLogRepo struct{ db *gorm.DB }

func (r *WebhookLogRepo) Create(l *model.WebhookLog) error {
	l.ResponseSnippet = truncateRunes(l.ResponseSnippet, 500)
	l.ErrorMsg = truncateRunes(l.ErrorMsg, 1000)
	return r.db.Create(l).Error
}

func (r *WebhookLogRepo) ListBySite(siteID uint, limit int) ([]model.WebhookLog, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var out []model.WebhookLog
	err := r.db.Where("site_id = ?", siteID).Order("id DESC").Limit(limit).Find(&out).Error
	return out, err
}

// PruneBefore deletes webhook delivery logs older than cutoff.
func (r *WebhookLogRepo) PruneBefore(cutoff time.Time) error {
	return r.db.Where("created_at < ?", cutoff).Delete(&model.WebhookLog{}).Error
}

func truncateRunes(s string, max int) string {
	if len(s) <= max {
		return s
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}

// ---------- User ----------

type UserRepo struct{ db *gorm.DB }

func (r *UserRepo) Count() (int64, error) {
	var n int64
	err := r.db.Model(&model.User{}).Count(&n).Error
	return n, err
}

func (r *UserRepo) GetByUsername(name string) (*model.User, error) {
	var u model.User
	if err := r.db.Where("username = ?", name).First(&u).Error; err != nil {
		return nil, err
	}
	return &u, nil
}

func (r *UserRepo) Get(id uint) (*model.User, error) {
	var u model.User
	if err := r.db.First(&u, id).Error; err != nil {
		return nil, err
	}
	return &u, nil
}

func (r *UserRepo) Create(u *model.User) error { return r.db.Create(u).Error }

func (r *UserRepo) Save(u *model.User) error { return r.db.Save(u).Error }

// SetPassword replaces the password hash and bumps token_version in one
// statement, so every token issued before the change stops working.
func (r *UserRepo) SetPassword(id uint, hash string) error {
	return r.db.Model(&model.User{}).Where("id = ?", id).Updates(map[string]any{
		"password_hash": hash,
		"token_version": gorm.Expr("token_version + ?", 1),
	}).Error
}

// RevokeTokens bumps token_version, invalidating all tokens issued to the user.
func (r *UserRepo) RevokeTokens(id uint) error {
	return r.db.Model(&model.User{}).Where("id = ?", id).
		UpdateColumn("token_version", gorm.Expr("token_version + ?", 1)).Error
}

// ---------- Setting ----------

type SettingRepo struct{ db *gorm.DB }

func (r *SettingRepo) Get(key string) (string, bool) {
	var s model.Setting
	if err := r.db.First(&s, "key = ?", key).Error; err != nil {
		return "", false
	}
	return s.Value, true
}

func (r *SettingRepo) GetOr(key, def string) string {
	if v, ok := r.Get(key); ok {
		return v
	}
	return def
}

func (r *SettingRepo) Set(key, value string) error {
	s := model.Setting{Key: key, Value: value, UpdatedAt: time.Now()}
	return r.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value", "updated_at"}),
	}).Create(&s).Error
}

func (r *SettingRepo) SetMany(kv map[string]string) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		repo := &SettingRepo{tx}
		for k, v := range kv {
			if err := repo.Set(k, v); err != nil {
				return err
			}
		}
		return nil
	})
}
