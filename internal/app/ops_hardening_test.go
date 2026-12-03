package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/woo/ai-seo-system/internal/model"
	"github.com/woo/ai-seo-system/internal/repository"
	"github.com/woo/ai-seo-system/internal/service/seo_push"
)

func TestIndexNowKeyRouteAndOpsAPIs(t *testing.T) {
	a, c := newTestApp(t)
	c.token = c.json("POST", "/api/v1/auth/login", map[string]string{
		"username": "admin", "password": "password123",
	}, 200)["token"].(string)

	site := c.json("POST", "/api/v1/sites", map[string]any{
		"domain": "ops.test", "name": "Ops", "push_indexnow": true, "language": "zh-CN",
	}, 201)
	siteID := uint(site["id"].(float64))
	key := site["indexnow_key"].(string)
	if key == "" {
		t.Fatal("missing indexnow_key")
	}

	w := c.do("GET", "/"+key+".txt", nil, "ops.test")
	if w.Code != http.StatusOK || w.Body.String() != key {
		t.Fatalf("indexnow key file: %d %q", w.Code, w.Body.String())
	}

	now := time.Now()
	art := &model.Article{
		SiteID: siteID, Slug: "ops-art", Title: "Ops Art", Status: model.ArticlePublished,
		PublishedAt: &now, Category: "ops-cluster",
	}
	if err := a.Repos.Articles.Create(art); err != nil {
		t.Fatal(err)
	}
	topic := &model.Topic{SiteID: siteID, Slug: "ops-cluster", Title: "Ops Hub", ClusterGroup: "ops-cluster"}
	if err := a.Repos.Topics.Upsert(topic); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	a.Svc.Pusher.IndexNowEndpoint = srv.URL

	push := c.json("POST", fmt.Sprintf("/api/v1/sites/%d/push-urls", siteID), nil, 200)
	if int(push["articles_queued"].(float64)) < 1 {
		t.Fatalf("expected article queued: %#v", push)
	}

	if _, err := a.Repos.Keywords.BulkCreate([]model.Keyword{{
		SiteID: siteID, Keyword: "failed-one", Status: model.KeywordFailed, ErrorMsg: "boom",
	}}); err != nil {
		t.Fatal(err)
	}
	retry := c.json("POST", fmt.Sprintf("/api/v1/sites/%d/retry-failed-keywords", siteID), nil, 200)
	if int(retry["reset"].(float64)) < 1 {
		t.Fatalf("expected reset >=1: %#v", retry)
	}
	counts, _ := a.Repos.Keywords.CountByStatus(siteID)
	if counts[model.KeywordFailed] != 0 || counts[model.KeywordPending] < 1 {
		t.Fatalf("keyword statuses %#v", counts)
	}

	backfill := c.json("POST", fmt.Sprintf("/api/v1/sites/%d/backfill-covers", siteID), nil, http.StatusAccepted)
	if backfill["started"] != true {
		t.Fatalf("backfill %#v", backfill)
	}
}

func TestRelatedAndDailyStatRollup(t *testing.T) {
	a, c := newTestApp(t)
	c.token = c.json("POST", "/api/v1/auth/login", map[string]string{
		"username": "admin", "password": "password123",
	}, 200)["token"].(string)
	site := c.json("POST", "/api/v1/sites", map[string]any{
		"domain": "stat.test", "name": "Stat", "theme_name": "default",
	}, 201)
	siteID := uint(site["id"].(float64))

	now := time.Now()
	older := now.Add(-time.Hour)
	a1 := &model.Article{SiteID: siteID, Slug: "a1", Title: "A1", Status: model.ArticlePublished, PublishedAt: &older, Category: "cluster-x"}
	a2 := &model.Article{SiteID: siteID, Slug: "a2", Title: "A2", Status: model.ArticlePublished, PublishedAt: &now, Category: "cluster-x"}
	a3 := &model.Article{SiteID: siteID, Slug: "a3", Title: "A3", Status: model.ArticlePublished, PublishedAt: &now, Category: "other"}
	for _, art := range []*model.Article{a1, a2, a3} {
		if err := a.Repos.Articles.Create(art); err != nil {
			t.Fatal(err)
		}
	}
	related, err := a.Repos.Articles.Related(siteID, a1.ID, "cluster-x", 6)
	if err != nil || len(related) < 1 || related[0].Slug != "a2" {
		t.Fatalf("related prefer same category: %#v err=%v", related, err)
	}

	_ = a.Repos.Topics.Upsert(&model.Topic{SiteID: siteID, Slug: "cluster-x", Title: "Cluster X", ClusterGroup: "cluster-x"})
	hot, err := a.Repos.Topics.Hot(siteID, 8)
	if err != nil || len(hot) == 0 || hot[0].ClusterGroup != "cluster-x" {
		t.Fatalf("hot topics %#v err=%v", hot, err)
	}

	day := now.Format("2006-01-02")
	if err := a.Repos.VisitLogs.TouchBatch([]repository.VisitTouch{
		{SiteID: siteID, Day: day, IPHash: "hash1", Hits: 2},
		{SiteID: siteID, Day: day, IPHash: "hash2", Hits: 1},
	}); err != nil {
		t.Fatal(err)
	}
	_ = a.Repos.BotLogs.CreateBatch([]model.BotLog{
		{SiteID: siteID, Day: day, Bot: "Googlebot"},
		{SiteID: siteID, Day: day, Bot: "GPTBot"},
	})
	_ = a.Repos.PushLogs.Create(&model.PushLog{SiteID: siteID, Engine: seo_push.EngineIndexNow, Success: true, URL: "https://stat.test/x"})

	a.Svc.RollupDailyStat(day)
	st, err := a.Repos.DailyStats.Get(siteID, day)
	if err != nil {
		t.Fatal(err)
	}
	if st.RealUV != 2 || st.RealPV < 3 || st.BotHits != 2 || st.AIBotHits != 1 || st.ArticlesPublished < 2 || st.PushSuccess < 1 {
		t.Fatalf("daily stat %#v", st)
	}

	page := c.do("GET", model.ArticlePath(a1.Slug), nil, "stat.test")
	if page.Code != 200 {
		t.Fatalf("article page %d", page.Code)
	}
	body := page.Body.String()
	if !strings.Contains(body, "A2") {
		t.Fatalf("related article missing from page")
	}
	if !strings.Contains(body, model.TopicPath("cluster-x")) {
		t.Fatalf("hot topic link missing from page")
	}
}
