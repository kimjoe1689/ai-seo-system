package repository

import (
	"errors"
	"sort"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/woo/ai-seo-system/internal/model"
)

type ArticleRepo struct{ db *gorm.DB }

type ArticleFilter struct {
	SiteID   uint
	Status   string
	Category string
	Tag      string
	Query    string
	Page
}

// listColumns omits the heavy body columns for list views.
var listColumns = []string{
	"id", "site_id", "keyword_id", "slug", "title", "meta_description", "cover_image_url",
	"status", "published_at", "category", "tags", "prompt_profile", "created_at", "updated_at",
}

func escapeLike(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	return strings.ReplaceAll(s, `_`, `\_`)
}

func (r *ArticleRepo) filtered(f ArticleFilter) *gorm.DB {
	q := r.db.Model(&model.Article{})
	if f.SiteID > 0 {
		q = q.Where("site_id = ?", f.SiteID)
	}
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	if f.Category != "" {
		q = q.Where("category = ?", f.Category)
	}
	if f.Tag != "" {
		q = q.Where("(',' || tags || ',') LIKE ? ESCAPE '\\'", "%,"+escapeLike(f.Tag)+",%")
	}
	if f.Query != "" {
		q = q.Where("title LIKE ? ESCAPE '\\'", "%"+escapeLike(f.Query)+"%")
	}
	return q
}

// List is used by the admin dashboard (any status, newest first).
func (r *ArticleRepo) List(f ArticleFilter) ([]model.Article, int64, error) {
	f.Page = f.Page.Normalize()
	q := r.filtered(f)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var out []model.Article
	err := q.Select(listColumns).Order("id DESC").Limit(f.PageSize).Offset(f.Offset()).Find(&out).Error
	return out, total, err
}

// ListPublished is used by the public site (newest published first).
func (r *ArticleRepo) ListPublished(f ArticleFilter) ([]model.Article, int64, error) {
	f.Page = f.Page.Normalize()
	f.Status = model.ArticlePublished
	q := r.filtered(f)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var out []model.Article
	err := q.Select(listColumns).Order("published_at DESC, id DESC").Limit(f.PageSize).Offset(f.Offset()).Find(&out).Error
	return out, total, err
}

// LatestPublished returns the newest published articles for feeds and
// llms.txt; withBody adds the markdown, FAQ and drama columns.
func (r *ArticleRepo) LatestPublished(siteID uint, limit int, withBody bool) ([]model.Article, error) {
	cols := append(append([]string{}, listColumns...), "drama_json")
	if withBody {
		cols = append(cols, "content_markdown", "faq_json")
	}
	var out []model.Article
	err := r.db.Select(cols).
		Where("site_id = ? AND status = ?", siteID, model.ArticlePublished).
		Order("published_at DESC, id DESC").Limit(limit).Find(&out).Error
	return out, err
}

// SetSocial stores a social pack without touching updated_at (it must not
// change the article's dateModified / sitemap lastmod).
func (r *ArticleRepo) SetSocial(id uint, pack *model.SocialPack) error {
	return r.db.Model(&model.Article{ID: id}).Select("social_snippets_json").UpdateColumns(&model.Article{Social: pack}).Error
}

func (r *ArticleRepo) Get(id uint) (*model.Article, error) {
	var a model.Article
	if err := r.db.First(&a, id).Error; err != nil {
		return nil, err
	}
	return &a, nil
}

func (r *ArticleRepo) GetPublishedBySlug(siteID uint, slug string) (*model.Article, error) {
	var a model.Article
	err := r.db.Where("site_id = ? AND slug = ? AND status = ?", siteID, slug, model.ArticlePublished).First(&a).Error
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (r *ArticleRepo) Create(a *model.Article) error { return r.db.Create(a).Error }

func (r *ArticleRepo) Save(a *model.Article) error { return r.db.Save(a).Error }

func (r *ArticleRepo) Delete(id uint) error { return r.db.Delete(&model.Article{}, id).Error }

// MarkPublished flips an unpublished article to published in one conditional
// UPDATE. It reports false when the article was already published (e.g. by a
// concurrent tick or another process), so side effects run exactly once.
func (r *ArticleRepo) MarkPublished(id uint, at time.Time) (bool, error) {
	res := r.db.Model(&model.Article{}).Where("id = ? AND status <> ?", id, model.ArticlePublished).
		Updates(map[string]any{"status": model.ArticlePublished, "published_at": at})
	return res.RowsAffected > 0, res.Error
}

// MarkDraft takes an article offline without touching its other columns.
func (r *ArticleRepo) MarkDraft(id uint) error {
	return r.db.Model(&model.Article{}).Where("id = ?", id).
		Updates(map[string]any{"status": model.ArticleDraft, "published_at": nil}).Error
}

func (r *ArticleRepo) ExistsForKeyword(keywordID uint) (bool, error) {
	var n int64
	err := r.db.Model(&model.Article{}).Where("keyword_id = ?", keywordID).Count(&n).Error
	return n > 0, err
}

func (r *ArticleRepo) SlugExists(siteID uint, slug string) (bool, error) {
	var n int64
	err := r.db.Model(&model.Article{}).Where("site_id = ? AND slug = ?", siteID, slug).Count(&n).Error
	return n > 0, err
}

func (r *ArticleRepo) CountPublishedSince(siteID uint, since time.Time) (int64, error) {
	var n int64
	err := r.db.Model(&model.Article{}).
		Where("site_id = ? AND status = ? AND published_at >= ?", siteID, model.ArticlePublished, since).
		Count(&n).Error
	return n, err
}

func (r *ArticleRepo) CountDrafts(siteID uint) (int64, error) {
	var n int64
	err := r.db.Model(&model.Article{}).Where("site_id = ? AND status = ?", siteID, model.ArticleDraft).Count(&n).Error
	return n, err
}

// CountPublished counts published articles; siteID 0 means all sites.
func (r *ArticleRepo) CountPublished(siteID uint) (int64, error) {
	var n int64
	q := r.db.Model(&model.Article{}).Where("status = ?", model.ArticlePublished)
	if siteID > 0 {
		q = q.Where("site_id = ?", siteID)
	}
	err := q.Count(&n).Error
	return n, err
}

// CoverCoverage returns published articles with/without a cover image.
func (r *ArticleRepo) CoverCoverage(siteID uint) (withCover, total int64, err error) {
	q := r.db.Model(&model.Article{}).Where("status = ?", model.ArticlePublished)
	if siteID > 0 {
		q = q.Where("site_id = ?", siteID)
	}
	if err = q.Count(&total).Error; err != nil {
		return 0, 0, err
	}
	err = q.Where("cover_image_url <> ''").Count(&withCover).Error
	return withCover, total, err
}

// ListPublishedByCategory returns published articles in a category/cluster.
func (r *ArticleRepo) ListPublishedByCategory(siteID uint, category string, limit int) ([]model.Article, error) {
	if limit <= 0 {
		limit = 50
	}
	var out []model.Article
	err := r.db.Select(listColumns).
		Where("site_id = ? AND status = ? AND category = ?", siteID, model.ArticlePublished, category).
		Order("published_at DESC, id DESC").Limit(limit).Find(&out).Error
	return out, err
}

func (r *ArticleRepo) OldestDrafts(siteID uint, limit int) ([]model.Article, error) {
	var out []model.Article
	err := r.db.Where("site_id = ? AND status = ?", siteID, model.ArticleDraft).
		Order("id ASC").Limit(limit).Find(&out).Error
	return out, err
}

// SitemapEntry is the minimal projection for sitemap generation.
type SitemapEntry struct {
	Slug        string
	UpdatedAt   time.Time
	PublishedAt *time.Time
}

func (r *ArticleRepo) SitemapEntries(siteID uint, limit, offset int) ([]SitemapEntry, error) {
	if limit < 0 {
		limit = 0
	}
	if offset < 0 {
		offset = 0
	}
	var out []SitemapEntry
	err := r.db.Model(&model.Article{}).
		Select("slug, updated_at, published_at").
		Where("site_id = ? AND status = ?", siteID, model.ArticlePublished).
		Order("published_at DESC, id DESC").Limit(limit).Offset(offset).Scan(&out).Error
	return out, err
}

type NameCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

func (r *ArticleRepo) Categories(siteID uint) ([]NameCount, error) {
	var rows []NameCount
	err := r.db.Model(&model.Article{}).
		Select("category AS name, COUNT(*) AS count").
		Where("site_id = ? AND status = ? AND category <> ''", siteID, model.ArticlePublished).
		Group("category").Order("count DESC, name ASC").Scan(&rows).Error
	return rows, err
}

// Tags aggregates the comma separated tag column of the most recent articles.
func (r *ArticleRepo) Tags(siteID uint, limit int) ([]NameCount, error) {
	var raw []string
	err := r.db.Model(&model.Article{}).
		Where("site_id = ? AND status = ? AND tags <> ''", siteID, model.ArticlePublished).
		Order("published_at DESC").Limit(2000).Pluck("tags", &raw).Error
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	for _, line := range raw {
		for _, t := range strings.Split(line, ",") {
			if t = strings.TrimSpace(t); t != "" {
				counts[t]++
			}
		}
	}
	out := make([]NameCount, 0, len(counts))
	for k, v := range counts {
		out = append(out, NameCount{Name: k, Count: v})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (r *ArticleRepo) Related(siteID, excludeID uint, category string, limit int) ([]model.Article, error) {
	if limit <= 0 {
		limit = 6
	}
	var out []model.Article
	seen := map[uint]struct{}{excludeID: {}}
	appendUnique := func(items []model.Article) {
		for _, a := range items {
			if _, ok := seen[a.ID]; ok {
				continue
			}
			seen[a.ID] = struct{}{}
			out = append(out, a)
			if len(out) >= limit {
				return
			}
		}
	}
	// Prefer same cluster/category (keeps old posts linking to newer siblings).
	if category != "" {
		var same []model.Article
		_ = r.db.Select(listColumns).
			Where("site_id = ? AND status = ? AND id <> ? AND category = ?", siteID, model.ArticlePublished, excludeID, category).
			Order("published_at DESC").Limit(limit).Find(&same)
		appendUnique(same)
	}
	if len(out) < limit {
		var latest []model.Article
		_ = r.db.Select(listColumns).
			Where("site_id = ? AND status = ? AND id <> ?", siteID, model.ArticlePublished, excludeID).
			Order("published_at DESC").Limit(limit * 2).Find(&latest)
		appendUnique(latest)
	}
	return out, nil
}

// WithoutCover lists published articles missing a cover image.
func (r *ArticleRepo) WithoutCover(siteID uint, limit int) ([]model.Article, error) {
	if limit <= 0 {
		limit = 200
	}
	var out []model.Article
	err := r.db.Select(listColumns).
		Where("site_id = ? AND status = ? AND (cover_image_url = '' OR cover_image_url IS NULL)", siteID, model.ArticlePublished).
		Order("id ASC").Limit(limit).Find(&out).Error
	return out, err
}

// PendingPush returns published articles from the last window that have never
// been pushed successfully, or whose latest push attempt failed.
func (r *ArticleRepo) PendingPush(siteID uint, since time.Time, limit int) ([]model.Article, error) {
	if limit <= 0 {
		limit = 100
	}
	var out []model.Article
	err := r.db.Raw(`
SELECT a.id, a.site_id, a.keyword_id, a.slug, a.title, a.meta_description, a.cover_image_url,
       a.status, a.published_at, a.category, a.tags, a.prompt_profile, a.created_at, a.updated_at
FROM articles a
WHERE a.site_id = ? AND a.status = ? AND a.published_at >= ?
  AND (
    NOT EXISTS (
      SELECT 1 FROM push_logs p
      WHERE p.article_id = a.id AND p.success = ? AND p.engine <> 'webhook'
    )
    OR EXISTS (
      SELECT 1 FROM push_logs p
      WHERE p.article_id = a.id AND p.success = ? AND p.engine <> 'webhook'
        AND p.created_at >= ?
        AND NOT EXISTS (
          SELECT 1 FROM push_logs p2
          WHERE p2.article_id = a.id AND p2.success = ? AND p2.engine <> 'webhook'
            AND p2.created_at > p.created_at
        )
    )
  )
ORDER BY a.published_at DESC
LIMIT ?`, siteID, model.ArticlePublished, since, true, false, since, true, limit).Scan(&out).Error
	return out, err
}

// LinkCandidate is a published article that can be the target of an internal link.
type LinkCandidate struct {
	Keyword string
	Slug    string
	Title   string
}

// LinkCandidates returns the published articles of a site together with the
// keyword they target (used for automatic internal linking).
func (r *ArticleRepo) LinkCandidates(siteID, excludeID uint, limit int) ([]LinkCandidate, error) {
	var out []LinkCandidate
	err := r.db.Table("articles").
		Select("keywords.keyword AS keyword, articles.slug AS slug, articles.title AS title").
		Joins("JOIN keywords ON keywords.id = articles.keyword_id").
		Where("articles.site_id = ? AND articles.status = ? AND articles.id <> ?", siteID, model.ArticlePublished, excludeID).
		Order("articles.published_at DESC").Limit(limit).Scan(&out).Error
	return out, err
}

// PublishedTimes returns publish timestamps since a given time (for the daily chart).
func (r *ArticleRepo) PublishedTimes(siteID uint, since time.Time) ([]time.Time, error) {
	var out []time.Time
	q := r.db.Model(&model.Article{}).Where("status = ? AND published_at >= ?", model.ArticlePublished, since)
	if siteID > 0 {
		q = q.Where("site_id = ?", siteID)
	}
	err := q.Pluck("published_at", &out).Error
	return out, err
}

// CreateUniqueSlug inserts the article, appending -2, -3 ... to the slug on collision.
func (r *ArticleRepo) CreateUniqueSlug(a *model.Article) error {
	base := a.Slug
	if base == "" {
		return errors.New("empty slug")
	}
	for i := 0; i < 50; i++ {
		cand := base
		if i > 0 {
			cand = base + "-" + strconv.Itoa(i+1)
		}
		exists, err := r.SlugExists(a.SiteID, cand)
		if err != nil {
			return err
		}
		if !exists {
			a.Slug = cand
			return r.Create(a)
		}
	}
	return errors.New("could not allocate unique slug")
}
