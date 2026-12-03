package repository

import (
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/woo/ai-seo-system/internal/model"
)

type KeywordRepo struct{ db *gorm.DB }

type KeywordFilter struct {
	SiteID       uint
	Status       string
	Intent       string
	ClusterGroup string
	Query        string
	Page
}

func (r *KeywordRepo) List(f KeywordFilter) ([]model.Keyword, int64, error) {
	f.Page = f.Page.Normalize()
	q := r.db.Model(&model.Keyword{})
	if f.SiteID > 0 {
		q = q.Where("site_id = ?", f.SiteID)
	}
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	if f.Intent != "" {
		q = q.Where("intent = ?", f.Intent)
	}
	if f.ClusterGroup != "" {
		q = q.Where("cluster_group = ?", f.ClusterGroup)
	}
	if f.Query != "" {
		q = q.Where("keyword LIKE ?", "%"+f.Query+"%")
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var out []model.Keyword
	err := q.Order("priority DESC, id DESC").Limit(f.PageSize).Offset(f.Offset()).Find(&out).Error
	return out, total, err
}

func (r *KeywordRepo) Get(id uint) (*model.Keyword, error) {
	var k model.Keyword
	if err := r.db.First(&k, id).Error; err != nil {
		return nil, err
	}
	return &k, nil
}

func (r *KeywordRepo) Save(k *model.Keyword) error { return r.db.Save(k).Error }

// BulkCreate inserts keywords, silently skipping (site_id, keyword) duplicates.
// It returns the number of rows actually inserted.
func (r *KeywordRepo) BulkCreate(items []model.Keyword) (int64, error) {
	if len(items) == 0 {
		return 0, nil
	}
	res := r.db.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(&items, 200)
	return res.RowsAffected, res.Error
}

func (r *KeywordRepo) Delete(id uint) error { return r.db.Delete(&model.Keyword{}, id).Error }

func (r *KeywordRepo) DeleteMany(ids []uint) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	res := r.db.Where("id IN ?", ids).Delete(&model.Keyword{})
	return res.RowsAffected, res.Error
}

// Claim atomically moves a keyword from pending/failed to generating.
// Returns false if somebody else already claimed it.
func (r *KeywordRepo) Claim(id uint) (bool, error) {
	res := r.db.Model(&model.Keyword{}).
		Where("id = ? AND status IN ?", id, []string{model.KeywordPending, model.KeywordFailed}).
		Updates(map[string]any{"status": model.KeywordGenerating, "error_msg": ""})
	return res.RowsAffected == 1, res.Error
}

func (r *KeywordRepo) SetStatus(id uint, status, errMsg string) error {
	if len(errMsg) > 1000 {
		errMsg = errMsg[:1000]
	}
	return r.db.Model(&model.Keyword{}).Where("id = ?", id).
		Updates(map[string]any{"status": status, "error_msg": errMsg}).Error
}

// ResetStuck puts keywords that were left in "generating" (e.g. crash) back to pending.
func (r *KeywordRepo) ResetStuck() error {
	return r.db.Model(&model.Keyword{}).Where("status = ?", model.KeywordGenerating).
		Update("status", model.KeywordPending).Error
}

// ResetFailed sets all failed keywords of a site back to pending so they re-enter the queue.
func (r *KeywordRepo) ResetFailed(siteID uint) (int64, error) {
	res := r.db.Model(&model.Keyword{}).
		Where("site_id = ? AND status = ?", siteID, model.KeywordFailed).
		Updates(map[string]any{"status": model.KeywordPending, "error_msg": ""})
	return res.RowsAffected, res.Error
}

// PickPending returns the highest priority pending keywords of a site.
func (r *KeywordRepo) PickPending(siteID uint, limit int) ([]model.Keyword, error) {
	var out []model.Keyword
	err := r.db.Where("site_id = ? AND status = ?", siteID, model.KeywordPending).
		Order("priority DESC, id ASC").Limit(limit).Find(&out).Error
	return out, err
}

func (r *KeywordRepo) CountByStatus(siteID uint) (map[string]int64, error) {
	type row struct {
		Status string
		N      int64
	}
	var rows []row
	q := r.db.Model(&model.Keyword{}).Select("status, COUNT(*) AS n").Group("status")
	if siteID > 0 {
		q = q.Where("site_id = ?", siteID)
	}
	if err := q.Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := map[string]int64{}
	for _, r := range rows {
		out[r.Status] = r.N
	}
	return out, nil
}

func (r *KeywordRepo) CountGenerating(siteID uint) (int64, error) {
	var n int64
	err := r.db.Model(&model.Keyword{}).Where("site_id = ? AND status = ?", siteID, model.KeywordGenerating).Count(&n).Error
	return n, err
}
