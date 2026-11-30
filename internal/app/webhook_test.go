package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/woo/ai-seo-system/internal/model"
	"github.com/woo/ai-seo-system/internal/service/scheduler"
)

func TestTestWebhookEndpoint(t *testing.T) {
	type got struct {
		sig, event string
		body       []byte
	}
	var status atomic.Int32
	status.Store(http.StatusOK)
	ch := make(chan got, 4)
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		ch <- got{r.Header.Get(scheduler.HeaderWebhookSignature), r.Header.Get(scheduler.HeaderWebhookEvent), b}
		w.WriteHeader(int(status.Load()))
		_, _ = w.Write([]byte(`{"message":"Workflow was started"}`))
	}))
	defer hook.Close()

	_, c := newTestApp(t)
	site := c.json("POST", "/api/v1/sites", map[string]any{
		"domain": "hook.test", "language": "en", "target_market": "global", "push_indexnow": false,
		"webhook_url": hook.URL, "webhook_secret": "  topsecret  ",
	}, 201)
	if _, leaked := site["webhook_secret"]; leaked {
		t.Fatalf("webhook_secret leaked in response: %v", site)
	}
	if site["has_webhook_secret"] != true || site["webhook_secret_masked"] != "****cret" {
		t.Fatalf("redacted webhook_secret fields: %v", site)
	}
	siteID := int(site["id"].(float64))
	path := fmt.Sprintf("/api/v1/sites/%d/test-webhook", siteID)

	// Saved settings: signed sample event, receiver answer reported back.
	res := c.json("POST", path, nil, 200)
	if res["ok"] != true || res["status_code"].(float64) != 200 || res["signed"] != true || res["attempts"].(float64) != 1 ||
		res["response"] != `{"message":"Workflow was started"}` {
		t.Fatalf("test result: %v", res)
	}
	r := <-ch
	if r.sig != scheduler.Sign("topsecret", r.body) || r.event != scheduler.EventArticlePublished {
		t.Errorf("signature/event header: %q %q", r.sig, r.event)
	}
	var body map[string]any
	if err := json.Unmarshal(r.body, &body); err != nil {
		t.Fatal(err)
	}
	art := body["article"].(map[string]any)
	sn := body["social_snippets"].(map[string]any)
	if body["test"] != true || body["event"] != "article.published" || art["url"] != "http://hook.test/post/webhook-test" ||
		len(sn["x_thread"].([]any)) != 3 || body["site"].(map[string]any)["target_market"] != "global" {
		t.Errorf("sample payload: %s", r.body)
	}

	// Empty secret in test-webhook falls back to the stored DB secret (signed).
	status.Store(http.StatusInternalServerError)
	res = c.json("POST", path, map[string]any{"webhook_url": hook.URL + "/other", "webhook_secret": ""}, 200)
	if res["ok"] != false || res["status_code"].(float64) != 500 || res["signed"] != true || res["attempts"].(float64) != 1 {
		t.Errorf("fallback secret test result: %v", res)
	}
	if r := <-ch; r.sig != scheduler.Sign("topsecret", r.body) {
		t.Errorf("expected stored secret signature, got %q", r.sig)
	}

	// Explicit clear_webhook_secret tests unsigned.
	res = c.json("POST", path, map[string]any{"webhook_url": hook.URL + "/other", "clear_webhook_secret": true}, 200)
	if res["signed"] != false {
		t.Errorf("clear_webhook_secret should send unsigned: %v", res)
	}
	if r := <-ch; r.sig != "" {
		t.Errorf("unsigned test carried a signature: %q", r.sig)
	}

	// Unreachable receiver: reported, not a server error.
	dead := httptest.NewServer(http.NotFoundHandler())
	deadURL := dead.URL
	dead.Close()
	res = c.json("POST", path, map[string]any{"webhook_url": deadURL}, 200)
	if res["ok"] != false || res["status_code"].(float64) != 0 || res["error"] == "" {
		t.Errorf("unreachable result: %v", res)
	}

	// Verify WebhookLogs recorded all 4 test deliveries (newest first, article_id = 0).
	logs := c.json("GET", fmt.Sprintf("/api/v1/sites/%d/webhook-logs", siteID), nil, 200)["items"].([]any)
	if len(logs) != 4 {
		t.Fatalf("expected 4 webhook logs, got %d", len(logs))
	}
	newest := logs[0].(map[string]any)
	oldest := logs[3].(map[string]any)
	if newest["article_id"].(float64) != 0 || newest["status_code"].(float64) != 0 || newest["error_msg"] == "" {
		t.Errorf("newest webhook log: %v", newest)
	}
	if oldest["status_code"].(float64) != 200 || oldest["response_snippet"] != `{"message":"Workflow was started"}` {
		t.Errorf("oldest webhook log: %v", oldest)
	}

	c.json("POST", path, map[string]any{"webhook_url": ""}, 400)
	c.json("POST", path, map[string]any{"webhook_url": "ftp://x"}, 400)
	c.json("POST", "/api/v1/sites/99999/test-webhook", nil, 404)
	c.json("GET", "/api/v1/sites/99999/webhook-logs", nil, 404)
	c.json("PUT", fmt.Sprintf("/api/v1/sites/%d", siteID), map[string]any{
		"domain": "hook.test", "webhook_secret": string(make([]byte, 300)),
	}, 400)
}

func TestShutdownIsSafeAndIdempotent(t *testing.T) {
	a, c := newTestApp(t)
	c.json("POST", "/api/v1/sites", map[string]any{"domain": "late.test", "language": "en", "push_indexnow": false}, 201)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	a.Shutdown(ctx)

	// A crawler request finishing after shutdown must not panic the bot logger.
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Host = "late.test"
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; GPTBot/1.2; +https://openai.com/gptbot)")
	w := httptest.NewRecorder()
	c.router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("page after shutdown: %d", w.Code)
	}
	c.json("POST", "/api/v1/scheduler/run", nil, http.StatusServiceUnavailable)
	if err := a.Svc.Dispatcher.Submit(func(context.Context) {}); !errors.Is(err, scheduler.ErrDispatcherClosed) {
		t.Errorf("dispatcher accepts work after shutdown: %v", err)
	}
	a.Shutdown(ctx) // second call (t.Cleanup runs a third) must be a no-op
}

func TestConcurrentPublishFiresOnce(t *testing.T) {
	var deliveries atomic.Int32
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		deliveries.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer hook.Close()

	a, c := newTestApp(t)
	site := c.json("POST", "/api/v1/sites", map[string]any{
		"domain": "race.test", "language": "en", "push_indexnow": false, "webhook_url": hook.URL,
	}, 201)
	art := &model.Article{SiteID: uint(site["id"].(float64)), Slug: "once", Title: "Once", Status: model.ArticleDraft,
		ContentHTML: "<p>x</p>", ContentMarkdown: "x"}
	if err := a.Repos.Articles.Create(art); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := a.Svc.Publish(t.Context(), art.ID); err != nil {
				t.Errorf("publish: %v", err)
			}
		}()
	}
	wg.Wait()
	waitFor(t, "webhook delivery", 5*time.Second, func() bool { return deliveries.Load() >= 1 })
	time.Sleep(300 * time.Millisecond) // give duplicate deliveries a chance to show up
	if n := deliveries.Load(); n != 1 {
		t.Errorf("article.published delivered %d times, want exactly 1", n)
	}
	got, _ := a.Repos.Articles.Get(art.ID)
	if got.Status != model.ArticlePublished || got.PublishedAt == nil {
		t.Errorf("article state after publish: %s %v", got.Status, got.PublishedAt)
	}

	// Unpublish only flips the state; content stays intact.
	if err := a.Svc.Unpublish(art.ID); err != nil {
		t.Fatal(err)
	}
	got, _ = a.Repos.Articles.Get(art.ID)
	if got.Status != model.ArticleDraft || got.PublishedAt != nil || got.ContentMarkdown != "x" {
		t.Errorf("article after unpublish: %+v", got)
	}
}
