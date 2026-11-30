package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/woo/ai-seo-system/internal/model"
)

func TestSecretRedactionPreserveAndClear(t *testing.T) {
	a, c := newTestApp(t)

	// 1. Site secrets: webhook_secret and baidu_token never returned in plaintext.
	site := c.json("POST", "/api/v1/sites", map[string]any{
		"domain": "sec.test", "language": "zh-CN", "push_indexnow": false,
		"baidu_token": "baidu_tok_9876", "webhook_secret": "wh_sec_a1b2",
	}, 201)
	id := uint(site["id"].(float64))
	for _, key := range []string{"baidu_token", "webhook_secret"} {
		if _, exists := site[key]; exists {
			t.Fatalf("POST /sites leaked %s", key)
		}
	}
	if site["has_baidu_token"] != true || site["baidu_token_masked"] != "****9876" ||
		site["has_webhook_secret"] != true || site["webhook_secret_masked"] != "****a1b2" {
		t.Fatalf("unexpected redacted site response: %v", site)
	}

	// GET /sites and GET /sites/:id also redact.
	got := c.json("GET", fmt.Sprintf("/api/v1/sites/%d", id), nil, 200)
	if _, exists := got["webhook_secret"]; exists || got["has_webhook_secret"] != true {
		t.Fatalf("GET /sites/:id leaked or wrong: %v", got)
	}
	list := c.json("GET", "/api/v1/sites", nil, 200)["items"].([]any)
	for _, item := range list {
		m := item.(map[string]any)
		if _, ok := m["webhook_secret"]; ok {
			t.Fatalf("GET /sites leaked webhook_secret: %v", m)
		}
		if _, ok := m["baidu_token"]; ok {
			t.Fatalf("GET /sites leaked baidu_token: %v", m)
		}
	}

	// PUT with empty secrets or masked values preserves existing DB values.
	c.json("PUT", fmt.Sprintf("/api/v1/sites/%d", id), map[string]any{
		"domain": "sec.test", "name": "Updated",
		"baidu_token": "", "webhook_secret": "****a1b2",
	}, 200)
	dbSite, err := a.Repos.Sites.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if dbSite.BaiduToken != "baidu_tok_9876" || dbSite.WebhookSecret != "wh_sec_a1b2" {
		t.Fatalf("empty/masked PUT overwrote stored secrets: baidu=%q wh=%q", dbSite.BaiduToken, dbSite.WebhookSecret)
	}

	// PUT with new secret overwrites; explicit clear clears.
	upd := c.json("PUT", fmt.Sprintf("/api/v1/sites/%d", id), map[string]any{
		"domain": "sec.test", "clear_baidu_token": true, "webhook_secret": "new_secret_9999",
	}, 200)
	if upd["has_baidu_token"] != false || upd["baidu_token_masked"] != "" ||
		upd["has_webhook_secret"] != true || upd["webhook_secret_masked"] != "****9999" {
		t.Fatalf("after clear/update: %v", upd)
	}
	dbSite, _ = a.Repos.Sites.Get(id)
	if dbSite.BaiduToken != "" || dbSite.WebhookSecret != "new_secret_9999" {
		t.Fatalf("db after clear/update: baidu=%q wh=%q", dbSite.BaiduToken, dbSite.WebhookSecret)
	}

	// Clear webhook_secret explicitly.
	upd = c.json("PUT", fmt.Sprintf("/api/v1/sites/%d", id), map[string]any{
		"domain": "sec.test", "clear_webhook_secret": true,
	}, 200)
	if upd["has_webhook_secret"] != false {
		t.Fatalf("webhook_secret not cleared: %v", upd)
	}

	// 2. Settings: api_key and google_service_account_json redaction, preserve, and explicit clear.
	c.json("PUT", "/api/v1/settings", map[string]any{
		"llm":  map[string]any{"base_url": "https://api.example/v1", "api_key": "sk-1234567890abcd", "model": "gpt"},
		"push": map[string]any{"google_service_account_json": `{"client_email":"bot@p.iam.gserviceaccount.com","private_key":"pem"}`},
	}, 200)
	st := c.json("GET", "/api/v1/settings", nil, 200)
	llmCfg := st["llm"].(map[string]any)
	pushCfg := st["push"].(map[string]any)
	if _, leaked := llmCfg["api_key"]; leaked || llmCfg["api_key_set"] != true || llmCfg["api_key_masked"] != "****abcd" {
		t.Fatalf("llm settings redaction: %v", llmCfg)
	}
	if pushCfg["google_configured"] != true || pushCfg["google_client_email"] != "bot@p.iam.gserviceaccount.com" {
		t.Fatalf("push settings redaction: %v", pushCfg)
	}

	// PUT with masked api_key preserves stored key.
	c.json("PUT", "/api/v1/settings", map[string]any{
		"llm": map[string]any{"base_url": "https://api.example/v1", "api_key": "****abcd", "model": "gpt"},
	}, 200)
	if gotKey := a.Repos.Settings.GetOr("llm.api_key", ""); gotKey != "sk-1234567890abcd" {
		t.Fatalf("masked api_key overwrote stored key: %q", gotKey)
	}

	// Explicit clear of api_key and google service account.
	st = c.json("PUT", "/api/v1/settings", map[string]any{
		"llm":  map[string]any{"clear_api_key": true},
		"push": map[string]any{"clear_google_service_account": true},
	}, 200)
	if st["llm"].(map[string]any)["api_key_set"] != false || st["push"].(map[string]any)["google_configured"] != false {
		t.Fatalf("settings not cleared: %v", st)
	}
}

func TestWebhookLogFormalDeliveryAndPrune(t *testing.T) {
	longBody := strings.Repeat("x", 700)
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(longBody))
	}))
	defer hook.Close()

	a, c := newTestApp(t)
	site := c.json("POST", "/api/v1/sites", map[string]any{
		"domain": "whlog.test", "language": "en", "push_indexnow": false, "webhook_url": hook.URL,
	}, 201)
	siteID := uint(site["id"].(float64))
	art := &model.Article{SiteID: siteID, Slug: "logged", Title: "Logged", Status: model.ArticleDraft, ContentHTML: "<p>a</p>"}
	if err := a.Repos.Articles.Create(art); err != nil {
		t.Fatal(err)
	}
	c.json("POST", fmt.Sprintf("/api/v1/articles/%d/publish", art.ID), nil, 200)

	waitFor(t, "formal webhook log", 5*time.Second, func() bool {
		logs := c.json("GET", fmt.Sprintf("/api/v1/sites/%d/webhook-logs", siteID), nil, 200)["items"].([]any)
		return len(logs) == 1
	})
	logs := c.json("GET", fmt.Sprintf("/api/v1/sites/%d/webhook-logs", siteID), nil, 200)["items"].([]any)
	entry := logs[0].(map[string]any)
	if uint(entry["article_id"].(float64)) != art.ID || entry["event"] != "article.published" ||
		entry["status_code"].(float64) != 200 || entry["attempt"].(float64) != 1 ||
		len(entry["response_snippet"].(string)) != 500 {
		t.Fatalf("formal webhook log: %v", entry)
	}

	// Insert an old log (20 days ago) and verify PruneBefore(14d) deletes only the old one.
	old := &model.WebhookLog{
		SiteID: siteID, Event: "article.published", TargetURL: hook.URL, StatusCode: 200,
		CreatedAt: time.Now().AddDate(0, 0, -20),
	}
	if err := a.Repos.DB.Create(old).Error; err != nil {
		t.Fatal(err)
	}
	if err := a.Repos.WebhookLogs.PruneBefore(time.Now().AddDate(0, 0, -14)); err != nil {
		t.Fatal(err)
	}
	remaining, err := a.Repos.WebhookLogs.ListBySite(siteID, 50)
	if err != nil || len(remaining) != 1 || remaining[0].ID == old.ID {
		t.Fatalf("after 14d prune: %+v (err=%v)", remaining, err)
	}
}

func TestExpandDramaKeywordsAPI(t *testing.T) {
	_, c := newTestApp(t)
	cn := c.json("POST", "/api/v1/sites", map[string]any{
		"domain": "cn-drama.test", "language": "zh-CN", "target_market": "cn", "push_indexnow": false,
	}, 201)
	gl := c.json("POST", "/api/v1/sites", map[string]any{
		"domain": "gl-drama.test", "language": "en", "target_market": "global", "push_indexnow": false,
	}, 201)

	// CN expansion: strips existing 《》 and deduplicates duplicate lines.
	res := c.json("POST", "/api/v1/keywords/expand-drama", map[string]any{
		"site_id": cn["id"],
		"text":    "《契约新娘》\n契约新娘\n  \n闪婚总裁",
	}, 200)
	if res["market"] != "cn" || res["titles"].(float64) != 2 || res["generated"].(float64) != 8 || res["inserted"].(float64) != 8 {
		t.Fatalf("cn expand: %v", res)
	}
	// Repeating the same drama title skips all 4 duplicates in DB.
	res2 := c.json("POST", "/api/v1/keywords/expand-drama", map[string]any{
		"site_id": cn["id"], "text": "契约新娘",
	}, 200)
	if res2["inserted"].(float64) != 0 || res2["skipped"].(float64) != 4 {
		t.Fatalf("cn dedup: %v", res2)
	}

	// Global expansion.
	gres := c.json("POST", "/api/v1/keywords/expand-drama", map[string]any{
		"site_id": gl["id"], "text": "The Double Life\nthe double life",
	}, 200)
	if gres["market"] != "global" || gres["titles"].(float64) != 1 || gres["generated"].(float64) != 4 || gres["inserted"].(float64) != 4 {
		t.Fatalf("global expand: %v", gres)
	}

	// Empty titles -> 400.
	c.json("POST", "/api/v1/keywords/expand-drama", map[string]any{"site_id": gl["id"], "text": "   \n  "}, 400)
}
