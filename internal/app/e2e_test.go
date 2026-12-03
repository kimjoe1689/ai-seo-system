package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/woo/ai-seo-system/internal/config"
)

var kwRe = regexp.MustCompile(`Primary keyword: "([^"]+)"|Seed keyword: "([^"]+)"`)

// fakeLLM is an OpenAI-compatible server that answers each pipeline step.
func fakeLLM(t *testing.T) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer k" {
			http.Error(w, `{"error":{"message":"bad request"}}`, http.StatusUnauthorized)
			return
		}
		var req struct {
			Messages []struct{ Role, Content string } `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		prompt := req.Messages[len(req.Messages)-1].Content
		kw := ""
		if m := kwRe.FindStringSubmatch(prompt); m != nil {
			kw = m[1] + m[2]
		}
		slug := strings.ReplaceAll(kw, " ", "-")

		var reply string
		switch {
		case strings.Contains(prompt, "Create a social media distribution pack") && strings.Contains(prompt, `"xiaohongshu"`):
			reply = `{"xiaohongshu":{"title":"婚礼当天新娘被换了","body":"🔥 开局即高能\n💡 完整解析：{link}","tags":["#闪婚","#甜宠","#短剧推荐","#豪门","#反转","#霸总","#追剧","#红果短剧"]},` +
				`"douyin_script":{"hook":"婚礼当天，新娘被换了！","body":"她转身嫁给了陌生人。","ending":"评论区猜猜结局？","hashtags":["#短剧"]},` +
				`"zhihu_baijia":{"title":"这部短剧值得看吗？","body":"先说结论：值得。"}}`
		case strings.Contains(prompt, "Create a social media distribution pack"):
			reply = `{"shorts_script":{"hook":"She married a stranger.","body":"Then the CEO walked in.","ending":"Search the title!","hashtags":["#shortdrama"]},` +
				`"reddit_post":{"subreddit":"r/ShortDramas","title":"Thoughts on the ending?","body":"Just finished it."},` +
				`"pinterest_pin":{"title":"Ending explained","description":"Where to watch and the ending.","keywords":["short drama"]},` +
				`"x_thread":["1/3 Binge-worthy #shortdrama","2/3 The twist!","3/3 Full breakdown {link}"]}`
		case strings.Contains(prompt, "long-tail search queries"):
			reply = `{"keywords":[{"keyword":"` + kw + ` guide","intent":"informational","cluster":"Guides"},{"keyword":"` + kw + ` pricing","intent":"commercial","cluster":"Pricing"}]}`
		case strings.Contains(prompt, "Create an SEO article plan"):
			reply = `{"title":"All About ` + kw + `","slug":"` + slug + `","tags":["tag one","tag two"],"sections":[{"h2":"Basics","h3":["Start"]},{"h2":"Advanced","h3":[]}]}`
		case strings.Contains(prompt, "Write the complete article"):
			reply = "Welcome to our deep dive on " + kw + ". If you read about alpha topic first, this makes more sense.\n\n## Basics\n\n" +
				strings.Repeat("This paragraph explains the basics in detail with plenty of useful words. ", 6) +
				"\n\n### Start\n\n- step one\n- step two\n\n## Advanced\n\n" + strings.Repeat("Advanced material continues here. ", 8)
		case strings.Contains(prompt, "meta_description"):
			drama := ""
			if strings.Contains(prompt, `"drama"`) {
				drama = `,"drama":{"title":"` + kw + ` Series","genres":["Romance","Revenge"],"episodes":72,"cast":["Jane Roe"],"platforms":["ReelShort"],"tropes":["CEO","fake marriage"],"summary":"A binge-worthy revenge romance."}`
			}
			reply = `{"meta_description":"A concise description about ` + kw + `.","faqs":[{"question":"What is ` + kw + `?","answer":"It is a topic."},{"question":"Why care?","answer":"Because it matters."}]` + drama + `}`
		default:
			reply = "pong"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]string{"role": "assistant", "content": reply}}},
		})
	}))
}

type client struct {
	t      *testing.T
	router *gin.Engine
	token  string
}

func (c *client) do(method, path string, body any, host string) *httptest.ResponseRecorder {
	return c.doReq(method, path, body, host, nil)
}

func (c *client) doWithCookie(method, path string, cookie *http.Cookie) *httptest.ResponseRecorder {
	return c.doReq(method, path, nil, "", cookie)
}

func (c *client) doReq(method, path string, body any, host string, cookie *http.Cookie) *httptest.ResponseRecorder {
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, rdr)
	req.Header.Set("Content-Type", "application/json")
	if host != "" {
		req.Host = host
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	c.router.ServeHTTP(w, req)
	return w
}

func (c *client) json(method, path string, body any, wantStatus int) map[string]any {
	c.t.Helper()
	w := c.do(method, path, body, "")
	if w.Code != wantStatus {
		c.t.Fatalf("%s %s: status %d (want %d): %s", method, path, w.Code, wantStatus, w.Body.String())
	}
	out := map[string]any{}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return out
}

func waitFor(t *testing.T, what string, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %s", what)
}

func TestEndToEnd(t *testing.T) {
	llmSrv := fakeLLM(t)
	defer llmSrv.Close()

	var mu sync.Mutex
	var indexNowBodies []string
	inSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		indexNowBodies = append(indexNowBodies, string(b))
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer inSrv.Close()

	cfg := &config.Config{
		Addr: ":0", Env: "dev", DBDriver: "sqlite", DBDSN: ":memory:",
		JWTSecret: "test-secret", JWTExpire: time.Hour, AdminUser: "admin", AdminPassword: "password123",
		TemplatesDir: "../../templates", AdminDistDir: t.TempDir(), DataDir: t.TempDir(), DefaultTheme: "default",
		PublicScheme: "auto", EmbedWorker: true, WorkerConcurrency: 2, SchedulerEvery: time.Hour,
	}
	a, err := NewServer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Shutdown(context.Background())
	a.Svc.Pusher.IndexNowEndpoint = inSrv.URL

	gin.SetMode(gin.TestMode)
	c := &client{t: t, router: a.Router()}

	// ---- auth ----
	if w := c.do("GET", "/api/v1/sites", nil, ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", w.Code)
	}
	if w := c.do("POST", "/api/v1/auth/login", map[string]string{"username": "admin", "password": "wrong"}, ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("bad password should be 401, got %d", w.Code)
	}
	login := c.json("POST", "/api/v1/auth/login", map[string]string{"username": "admin", "password": "password123"}, 200)
	c.token = login["token"].(string)

	// ---- settings: LLM endpoint ----
	c.json("PUT", "/api/v1/settings", map[string]any{"llm": map[string]any{
		"base_url": llmSrv.URL + "/v1", "api_key": "k", "model": "fake", "temperature": 0.3,
	}}, 200)
	st := c.json("GET", "/api/v1/settings", nil, 200)
	if llmCfg := st["llm"].(map[string]any); llmCfg["api_key_set"] != true || strings.Contains(fmt.Sprint(llmCfg), `"k"`) {
		t.Fatalf("settings should mask api key: %v", llmCfg)
	}
	if res := c.json("POST", "/api/v1/settings/llm/test", map[string]any{}, 200); res["ok"] != true {
		t.Fatalf("llm test failed: %v", res)
	}

	// ---- site (multi-tenant) ----
	site := c.json("POST", "/api/v1/sites", map[string]any{
		"domain": "https://Example.com/", "name": "Example", "language": "en", "theme_name": "default",
		"daily_publish_count": 2, "push_indexnow": true,
	}, 201)
	siteID := uint(site["id"].(float64))
	indexNowKey := site["indexnow_key"].(string)
	if site["domain"] != "example.com" || indexNowKey == "" {
		t.Fatalf("site not normalised: %v", site)
	}
	c.json("POST", "/api/v1/sites", map[string]any{"domain": "example.com", "name": "dup"}, 409)
	c.json("POST", "/api/v1/sites", map[string]any{"domain": "x.com", "theme_name": "nope"}, 400)

	// ---- keywords: import + LLM expansion ----
	imp := c.json("POST", "/api/v1/keywords/import", map[string]any{
		"site_id": siteID, "text": "alpha topic\nbeta topic\nalpha topic", "cluster_group": "Basics",
	}, 200)
	if imp["inserted"].(float64) != 2 {
		t.Fatalf("import: %v", imp)
	}
	exp := c.json("POST", "/api/v1/keywords/expand", map[string]any{"site_id": siteID, "seed": "gamma", "count": 2}, 200)
	if exp["inserted"].(float64) != 2 {
		t.Fatalf("expand: %v", exp)
	}

	// ---- generation pipeline (auto publish): alpha first so beta can link to it ----
	kws := c.json("GET", fmt.Sprintf("/api/v1/keywords?site_id=%d&q=alpha", siteID), nil, 200)["items"].([]any)
	alphaID := kws[0].(map[string]any)["id"].(float64)
	q := c.json("POST", "/api/v1/keywords/generate", map[string]any{"ids": []float64{alphaID}, "auto_publish": true}, 200)
	if q["queued"].(float64) != 1 {
		t.Fatalf("generate: %v", q)
	}
	published := func() int {
		r := c.json("GET", fmt.Sprintf("/api/v1/articles?site_id=%d&status=published", siteID), nil, 200)
		return int(r["total"].(float64))
	}
	waitFor(t, "alpha article published", 15*time.Second, func() bool { return published() == 1 })

	kws = c.json("GET", fmt.Sprintf("/api/v1/keywords?site_id=%d&q=beta", siteID), nil, 200)["items"].([]any)
	betaID := kws[0].(map[string]any)["id"].(float64)
	c.json("POST", "/api/v1/keywords/generate", map[string]any{"ids": []float64{betaID}, "auto_publish": true}, 200)
	waitFor(t, "beta article published", 15*time.Second, func() bool { return published() == 2 })

	// ---- public SSR by Host ----
	get := func(path, host string) *httptest.ResponseRecorder { return c.do("GET", path, nil, host) }

	home := get("/", "example.com")
	if home.Code != 200 || !strings.Contains(home.Body.String(), "All About alpha topic") {
		t.Fatalf("home: %d %s", home.Code, home.Body.String())
	}
	if w := get("/", "EXAMPLE.com:8080"); w.Code != 200 {
		t.Fatalf("host with port/case should match: %d", w.Code)
	}
	if w := get("/", "www.example.com"); w.Code != 200 {
		t.Fatalf("www alias should match: %d", w.Code)
	}
	if w := get("/", "other.com"); w.Code != 404 {
		t.Fatalf("unknown host should 404: %d", w.Code)
	}

	beta := get("/post/beta-topic", "example.com")
	body := beta.Body.String()
	if beta.Code != 200 {
		t.Fatalf("beta: %d", beta.Code)
	}
	for _, want := range []string{
		`<link rel="canonical" href="https://example.com/post/beta-topic">`,
		`"@type":"Article"`, `"@type":"FAQPage"`, `application/ld+json`,
		`<a href="/post/alpha-topic">alpha topic</a>`, // automatic internal link
		"What is beta topic?",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("article page is missing %q", want)
		}
	}

	if w := get("/post/missing", "example.com"); w.Code != 404 {
		t.Errorf("missing article should 404, got %d", w.Code)
	}
	if w := get("/category/Basics", "example.com"); w.Code != 200 {
		t.Errorf("category: %d", w.Code)
	}
	if w := get("/tag/tag%20one", "example.com"); w.Code != 200 {
		t.Errorf("tag: %d", w.Code)
	}

	// ---- technical SEO ----
	sm := get("/sitemap.xml", "example.com")
	if sm.Code != 200 || !strings.Contains(sm.Header().Get("Content-Type"), "xml") ||
		!strings.Contains(sm.Body.String(), "https://example.com/post/alpha-topic") ||
		!strings.Contains(sm.Body.String(), "https://example.com/post/beta-topic") {
		t.Errorf("sitemap wrong: %d %s", sm.Code, sm.Body.String())
	}
	if rb := get("/robots.txt", "example.com").Body.String(); !strings.Contains(rb, "Sitemap: https://example.com/sitemap.xml") {
		t.Errorf("robots wrong: %s", rb)
	}
	if kf := get("/"+indexNowKey+".txt", "example.com"); kf.Code != 200 || kf.Body.String() != indexNowKey {
		t.Errorf("indexnow key file: %d %q", kf.Code, kf.Body.String())
	}

	// ---- IndexNow push after publish ----
	waitFor(t, "indexnow push", 10*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(indexNowBodies) >= 2
	})
	mu.Lock()
	if !strings.Contains(strings.Join(indexNowBodies, "\n"), `"keyLocation":"https://example.com/`+indexNowKey+`.txt"`) {
		t.Errorf("indexnow payload: %v", indexNowBodies)
	}
	mu.Unlock()
	logs := c.json("GET", fmt.Sprintf("/api/v1/push-logs?site_id=%d", siteID), nil, 200)["items"].([]any)
	if len(logs) < 2 || logs[0].(map[string]any)["success"] != true {
		t.Errorf("push logs: %v", logs)
	}

	// ---- bot analytics ----
	req := httptest.NewRequest("GET", "/post/alpha-topic", nil)
	req.Host = "example.com"
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)")
	c.router.ServeHTTP(httptest.NewRecorder(), req)
	waitFor(t, "bot log flushed", 10*time.Second, func() bool {
		top := c.json("GET", fmt.Sprintf("/api/v1/dashboard/top-pages?site_id=%d", siteID), nil, 200)["items"].([]any)
		return len(top) == 1 && top[0].(map[string]any)["path"] == "/post/alpha-topic"
	})
	bots := c.json("GET", fmt.Sprintf("/api/v1/dashboard/bots?site_id=%d&days=7", siteID), nil, 200)
	if bots["bots"].([]any)[0] != "Googlebot" {
		t.Errorf("bot trend: %v", bots)
	}
	arts := c.json("GET", fmt.Sprintf("/api/v1/dashboard/articles?site_id=%d&days=7", siteID), nil, 200)["items"].([]any)
	if last := arts[len(arts)-1].(map[string]any); last["count"].(float64) != 2 {
		t.Errorf("articles/day: %v", arts)
	}

	// ---- unpublish removes the page and sitemap entry immediately ----
	list := c.json("GET", fmt.Sprintf("/api/v1/articles?site_id=%d&q=beta", siteID), nil, 200)["items"].([]any)
	c.json("POST", fmt.Sprintf("/api/v1/articles/%v/unpublish", list[0].(map[string]any)["id"]), nil, 200)
	if w := get("/post/beta-topic", "example.com"); w.Code != 404 {
		t.Errorf("unpublished article should 404 (cache invalidation), got %d", w.Code)
	}
	if strings.Contains(get("/sitemap.xml", "example.com").Body.String(), "beta-topic") {
		t.Error("sitemap still lists unpublished article")
	}

	// ---- cron: tick queues generation, next tick drip-publishes the draft ----
	site2 := c.json("POST", "/api/v1/sites", map[string]any{
		"domain": "second.test", "name": "Second", "daily_publish_count": 1, "theme_name": "magazine", "push_indexnow": false,
	}, 201)
	id2 := uint(site2["id"].(float64))
	c.json("POST", "/api/v1/keywords", map[string]any{"site_id": id2, "keyword": "delta topic"}, 201)
	if err := a.Svc.HandleTick(context.Background()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "draft generated by tick", 15*time.Second, func() bool {
		r := c.json("GET", fmt.Sprintf("/api/v1/articles?site_id=%d&status=draft", id2), nil, 200)
		return r["total"].(float64) == 1
	})
	if w := get("/post/delta-topic", "second.test"); w.Code != 404 {
		t.Errorf("draft must not be public, got %d", w.Code)
	}
	if err := a.Svc.HandleTick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if w := get("/post/delta-topic", "second.test"); w.Code != 200 || !strings.Contains(w.Body.String(), "All About delta topic") {
		t.Errorf("tick should publish the draft with the magazine theme: %d", w.Code)
	}
}
