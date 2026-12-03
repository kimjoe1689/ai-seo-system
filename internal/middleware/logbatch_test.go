package middleware

import (
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/woo/ai-seo-system/internal/model"
	"github.com/woo/ai-seo-system/internal/repository"
)

func testRepos(t *testing.T) *repository.Repos {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file::memory:?cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := model.AutoMigrate(db); err != nil {
		t.Fatal(err)
	}
	return repository.New(db)
}

func TestBotLoggerFlushAndDrop(t *testing.T) {
	repos := testRepos(t)
	b := NewBotLogger(repos.BotLogs)
	defer b.Close()

	for i := 0; i < 150; i++ {
		select {
		case b.ch <- model.BotLog{SiteID: 1, Day: "2026-05-01", Bot: "Googlebot", Path: "/", CreatedAt: time.Now()}:
		default:
			b.dropped.Add(1)
		}
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		var n int64
		_ = repos.DB.Model(&model.BotLog{}).Count(&n)
		if n >= 100 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	b.Close()
	var n int64
	_ = repos.DB.Model(&model.BotLog{}).Count(&n)
	if n < 100 {
		t.Fatalf("expected flushed rows >= 100, got %d", n)
	}
}

func TestVisitLoggerFlush(t *testing.T) {
	repos := testRepos(t)
	v := NewVisitLogger(repos.VisitLogs)
	for i := 0; i < 50; i++ {
		v.ch <- visitEvent{SiteID: 1, Day: "2026-05-01", IPHash: "abc", Hits: 1}
	}
	// Distinct IPs to exercise batch upsert.
	for i := 0; i < 50; i++ {
		v.ch <- visitEvent{SiteID: 1, Day: "2026-05-01", IPHash: string(rune('a'+i%26)) + string(rune('0'+i/26)), Hits: 2}
	}
	time.Sleep(100 * time.Millisecond)
	v.Close()
	uv, err := repos.VisitLogs.CountUV(1, "2026-05-01")
	if err != nil || uv < 1 {
		t.Fatalf("uv=%d err=%v", uv, err)
	}
	pv, _ := repos.VisitLogs.SumHits(1, "2026-05-01")
	if pv < 50 {
		t.Fatalf("pv=%d", pv)
	}
}
