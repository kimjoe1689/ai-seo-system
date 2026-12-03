// Package repository wraps all database access behind small CRUD helpers.
package repository

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/woo/ai-seo-system/internal/config"
	"github.com/woo/ai-seo-system/internal/model"
)

// Repos bundles every repository.
type Repos struct {
	DB          *gorm.DB
	Sites       *SiteRepo
	Keywords    *KeywordRepo
	Articles    *ArticleRepo
	BotLogs     *BotLogRepo
	VisitLogs   *VisitLogRepo
	DailyStats  *DailyStatRepo
	Topics      *TopicRepo
	PushLogs    *PushLogRepo
	WebhookLogs *WebhookLogRepo
	Users       *UserRepo
	Settings    *SettingRepo
}

func New(db *gorm.DB) *Repos {
	return &Repos{
		DB:          db,
		Sites:       &SiteRepo{db},
		Keywords:    &KeywordRepo{db},
		Articles:    &ArticleRepo{db},
		BotLogs:     &BotLogRepo{db},
		VisitLogs:   &VisitLogRepo{db},
		DailyStats:  &DailyStatRepo{db},
		Topics:      &TopicRepo{db},
		PushLogs:    &PushLogRepo{db},
		WebhookLogs: &WebhookLogRepo{db},
		Users:       &UserRepo{db},
		Settings:    &SettingRepo{db},
	}
}

// Open connects to SQLite (pure Go driver, zero config) or PostgreSQL and
// runs AutoMigrate.
func Open(cfg *config.Config) (*gorm.DB, error) {
	var dialector gorm.Dialector
	switch cfg.DBDriver {
	case "sqlite":
		if dir := filepath.Dir(cfg.DBDSN); dir != "." && cfg.DBDSN != ":memory:" && !strings.HasPrefix(cfg.DBDSN, "file:") {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, err
			}
		}
		// WAL + busy timeout so the crawler-log writer and API can coexist.
		dsn := cfg.DBDSN
		if dsn != ":memory:" {
			dsn += "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(0)"
		}
		dialector = sqlite.Open(dsn)
	case "postgres", "postgresql":
		dialector = postgres.Open(cfg.DBDSN)
	default:
		return nil, fmt.Errorf("unsupported DB_DRIVER %q", cfg.DBDriver)
	}

	db, err := gorm.Open(dialector, &gorm.Config{Logger: logger.Default.LogMode(logger.Warn)})
	if err != nil {
		return nil, err
	}
	if cfg.DBDriver == "sqlite" {
		sqlDB, err := db.DB()
		if err == nil {
			sqlDB.SetMaxOpenConns(1) // SQLite: single writer avoids "database is locked"
		}
	}
	if err := model.AutoMigrate(db); err != nil {
		return nil, fmt.Errorf("auto migrate: %w", err)
	}
	return db, nil
}

// Page describes pagination input.
type Page struct {
	Page     int
	PageSize int
}

func (p Page) Normalize() Page {
	if p.Page < 1 {
		p.Page = 1
	}
	if p.PageSize < 1 {
		p.PageSize = 20
	}
	if p.PageSize > 200 {
		p.PageSize = 200
	}
	return p
}

func (p Page) Offset() int { return (p.Page - 1) * p.PageSize }
