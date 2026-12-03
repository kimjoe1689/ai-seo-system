package repository

import (
	"gorm.io/gorm"

	"github.com/woo/ai-seo-system/internal/model"
)

type SiteRepo struct{ db *gorm.DB }

func (r *SiteRepo) List() ([]model.Site, error) {
	var out []model.Site
	err := r.db.Order("id ASC").Find(&out).Error
	return out, err
}

func (r *SiteRepo) ListActive() ([]model.Site, error) {
	var out []model.Site
	err := r.db.Where("status = ?", model.SiteActive).Order("id ASC").Find(&out).Error
	return out, err
}

func (r *SiteRepo) Count() (int64, error) {
	var n int64
	err := r.db.Model(&model.Site{}).Count(&n).Error
	return n, err
}

func (r *SiteRepo) Get(id uint) (*model.Site, error) {
	var s model.Site
	if err := r.db.First(&s, id).Error; err != nil {
		return nil, err
	}
	return &s, nil
}

func (r *SiteRepo) GetByDomain(domain string) (*model.Site, error) {
	var s model.Site
	if err := r.db.Where("domain = ?", domain).First(&s).Error; err != nil {
		return nil, err
	}
	return &s, nil
}

func (r *SiteRepo) Create(s *model.Site) error { return r.db.Create(s).Error }

func (r *SiteRepo) Save(s *model.Site) error { return r.db.Save(s).Error }

// Delete removes a site together with everything that belongs to it.
func (r *SiteRepo) Delete(id uint) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		for _, m := range []any{&model.Article{}, &model.Keyword{}, &model.Topic{}, &model.BotLog{}, &model.VisitLog{}, &model.PushLog{}, &model.WebhookLog{}} {
			if err := tx.Where("site_id = ?", id).Delete(m).Error; err != nil {
				return err
			}
		}
		return tx.Delete(&model.Site{}, id).Error
	})
}
