package app

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/woo/ai-seo-system/internal/config"
	"github.com/woo/ai-seo-system/internal/model"
	"github.com/woo/ai-seo-system/internal/service/llm"
)

func newTestApp(t *testing.T) (*App, *client) {
	t.Helper()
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
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		a.Shutdown(ctx)
	})
	gin.SetMode(gin.TestMode)
	c := &client{t: t, router: a.Router()}
	c.token = c.json("POST", "/api/v1/auth/login", map[string]string{"username": "admin", "password": "password123"}, 200)["token"].(string)
	return a, c
}

// seedDramaArticles stores two published articles (a single-title page and a
// listicle) with long bodies, FAQ and drama facts.
func seedDramaArticles(t *testing.T, a *App, siteID uint, kind string) {
	t.Helper()
	para := strings.Repeat("The cliffhangers land every ninety seconds and the leads have real chemistry. ", 5)
	md := "Quick intro paragraph.\n\n## Quick Verdict\n\n> **Quick Verdict:** binge it.\n\n" + para +
		"\n\n## Plot Synopsis\n\n" + para + "\n\n" + para + "\n\n## Where to Watch\n\n| Platform | Episodes |\n|---|---|\n| ReelShort | 72 |\n\n" +
		para + "\n\n## Ending Explained\n\n> ⚠️ **Spoiler Alert:** ending ahead.\n\n" + para + "\n\n## Similar Dramas\n\n" + para
	html, err := llm.RenderMarkdown(md)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	series := &model.DramaMeta{Kind: model.DramaKindSeries, Title: "Contract Bride", Genres: []string{"Romance"}, Episodes: 72,
		Cast: []string{"Jane Roe"}, Platforms: []string{"ReelShort"}, Tropes: []string{"CEO"}, Summary: "A binge-worthy contract romance."}
	list := &model.DramaMeta{Kind: model.DramaKindList, Summary: "Our favourite CEO dramas.",
		Items: []model.DramaItem{{Title: "Contract Bride", Genre: "Romance"}, {Title: "Alpha's Return", Genre: "Werewolf"}}}
	for i, art := range []*model.Article{
		{Slug: "contract-bride-ending", Title: "Contract Bride Ending Explained", Drama: series},
		{Slug: "best-ceo-dramas", Title: "Best CEO Vertical Dramas", Drama: list},
	} {
		pub := now.Add(-time.Duration(i) * time.Hour)
		art.SiteID, art.Status, art.PublishedAt = siteID, model.ArticlePublished, &pub
		art.MetaDescription, art.ContentMarkdown, art.ContentHTML = "Description of "+art.Title, md, html
		art.Category, art.Tags, art.PromptProfile = "Short Dramas", "ceo,romance", kind
		art.FAQJSON = model.FAQList{{Question: "Where to watch?", Answer: "On the official app."}}
		if err := a.Repos.Articles.Create(art); err != nil {
			t.Fatal(err)
		}
	}
}

var classRe = regexp.MustCompile(`class="([^"]+)"`)

func classSet(html string) map[string]bool {
	out := map[string]bool{}
	for _, m := range classRe.FindAllStringSubmatch(html, -1) {
		for _, c := range strings.Fields(m[1]) {
			out[c] = true
		}
	}
	return out
}

func TestDramaThemesRender(t *testing.T) {
	a, c := newTestApp(t)
	themes := map[string]string{ // theme -> prompt profile
		"cinema-dark":       llm.ProfileGlobalDramaWatch,
		"wiki-guide":        llm.ProfileCNDramaGuide,
		"editorial-minimal": llm.ProfileGlobalDramaListicle,
		"portal-grid":       llm.ProfileCNDramaListicle,
	}
	articleClasses := map[string]map[string]bool{}
	for theme, profile := range themes {
		host := theme + ".test"
		site := c.json("POST", "/api/v1/sites", map[string]any{
			"domain": host, "name": theme, "theme_name": theme, "prompt_profile": profile, "language": "en",
			"cta_title": "Watch the full series", "cta_button_text": "Open app", "cta_url": "https://main.example/watch",
			"push_indexnow": false,
		}, 201)
		if site["prompt_profile"] != profile || site["target_market"] != llm.GetProfile(profile).Market {
			t.Fatalf("%s: site fields not saved: %v", theme, site)
		}
		seedDramaArticles(t, a, uint(site["id"].(float64)), profile)
		get := func(path string, want int) string {
			w := c.do("GET", path, nil, host)
			if w.Code != want {
				t.Fatalf("%s %s: status %d (want %d)", theme, path, w.Code, want)
			}
			return w.Body.String()
		}

		home := get("/", 200)
		if !strings.Contains(home, `data-theme="`+theme+`"`) || !strings.Contains(home, "Contract Bride Ending Explained") ||
			!strings.Contains(home, `"@type":"WebSite"`) || strings.Contains(home, "cdn.tailwindcss.com") {
			t.Errorf("%s home page wrong", theme)
		}
		for _, p := range []string{"/category/Short%20Dramas", "/tag/ceo"} {
			if body := get(p, 200); !strings.Contains(body, `"@type":"BreadcrumbList"`) || !strings.Contains(body, `aria-label="Breadcrumb"`) {
				t.Errorf("%s %s: breadcrumb missing", theme, p)
			}
		}
		get("/post/missing", 404)

		art := get("/post/contract-bride-ending", 200)
		for _, want := range []string{
			`"@type":"Article"`, `"@type":"FAQPage"`, `"@type":"BreadcrumbList"`, `"@type":"TVSeries"`,
			`"numberOfEpisodes":72`, `"about":{"@id":"http://` + host + `/post/contract-bride-ending#series"}`, // .test hosts are local -> http
			`data-cta="mid"`, `data-cta="end"`, "Watch the full series", "Open app",
			"utm_source=" + host, "utm_content=mid", `rel="nofollow noopener"`, "Where to watch?",
		} {
			if !strings.Contains(art, want) {
				t.Errorf("%s article is missing %q", theme, want)
			}
		}
		// The mid CTA sits inside the body (before the last section), the end CTA before the FAQ.
		body := art[strings.Index(art, `itemprop="articleBody"`):]
		mid, end := strings.Index(body, `data-cta="mid"`), strings.Index(body, `data-cta="end"`)
		if !(strings.Index(body, "Plot Synopsis") < mid && mid < strings.Index(body, "Similar Dramas") && mid < end &&
			end < strings.LastIndex(body, "Where to watch?")) {
			t.Errorf("%s: CTA positions wrong (mid=%d end=%d)", theme, mid, end)
		}
		list := get("/post/best-ceo-dramas", 200)
		if !strings.Contains(list, `"@type":"ItemList"`) || !strings.Contains(list, "Alpha&#39;s Return") {
			t.Errorf("%s: listicle ItemList / items missing", theme)
		}
		articleClasses[theme] = classSet(art)
	}

	// Anti-homogeneity: the class vocabularies of the article pages barely overlap.
	names := []string{"cinema-dark", "wiki-guide", "editorial-minimal", "portal-grid"}
	for i := range names {
		for j := i + 1; j < len(names); j++ {
			a, b := articleClasses[names[i]], articleClasses[names[j]]
			shared := 0
			for k := range a {
				if b[k] {
					shared++
				}
			}
			if shared*5 > len(a) || shared*5 > len(b) {
				t.Errorf("%s and %s share %d classes (%d / %d)", names[i], names[j], shared, len(a), len(b))
			}
		}
	}
}

func TestSiteDramaFieldsValidation(t *testing.T) {
	_, c := newTestApp(t)
	profiles := c.json("GET", "/api/v1/prompt-profiles", nil, 200)["items"].([]any)
	if len(profiles) != 5 {
		t.Fatalf("profiles: %v", profiles)
	}
	c.json("POST", "/api/v1/sites", map[string]any{"domain": "a.test", "prompt_profile": "nope"}, 400)
	c.json("POST", "/api/v1/sites", map[string]any{"domain": "a.test", "target_market": "mars"}, 400)
	c.json("POST", "/api/v1/sites", map[string]any{"domain": "a.test", "cta_url": "javascript:alert(1)"}, 400)
	site := c.json("POST", "/api/v1/sites", map[string]any{"domain": "zh.test", "language": "zh-CN"}, 201)
	if site["prompt_profile"] != "default" || site["target_market"] != "cn" {
		t.Errorf("defaults: %v", site)
	}
	site = c.json("PUT", fmt.Sprintf("/api/v1/sites/%v", site["id"]), map[string]any{
		"domain": "zh.test", "prompt_profile": llm.ProfileGlobalDramaWatch, "target_market": "global",
	}, 200)
	if site["prompt_profile"] != llm.ProfileGlobalDramaWatch || site["target_market"] != "global" {
		t.Errorf("update: %v", site)
	}
}

// The drama profile flows from the site through the LLM pipeline into the
// stored article and its JSON-LD; the signed preview renders drafts in any theme.
func TestDramaPipelineAndPreview(t *testing.T) {
	llmSrv := fakeLLM(t)
	defer llmSrv.Close()
	_, c := newTestApp(t)
	c.json("PUT", "/api/v1/settings", map[string]any{"llm": map[string]any{"base_url": llmSrv.URL + "/v1", "api_key": "k", "model": "fake"}}, 200)
	site := c.json("POST", "/api/v1/sites", map[string]any{
		"domain": "watch.test", "theme_name": "cinema-dark", "prompt_profile": llm.ProfileGlobalDramaWatch,
		"cta_url": "https://main.example/", "push_indexnow": false,
	}, 201)
	siteID := uint(site["id"].(float64))
	c.json("POST", "/api/v1/keywords", map[string]any{"site_id": siteID, "keyword": "contract bride"}, 201)
	kws := c.json("GET", fmt.Sprintf("/api/v1/keywords?site_id=%d", siteID), nil, 200)["items"].([]any)
	c.json("POST", "/api/v1/keywords/generate", map[string]any{"ids": []any{kws[0].(map[string]any)["id"]}}, 200)

	var artID float64
	waitFor(t, "drama draft generated", 15*time.Second, func() bool {
		r := c.json("GET", fmt.Sprintf("/api/v1/articles?site_id=%d&status=draft", siteID), nil, 200)
		if r["total"].(float64) == 1 {
			artID = r["items"].([]any)[0].(map[string]any)["id"].(float64)
			return true
		}
		return false
	})
	art := c.json("GET", fmt.Sprintf("/api/v1/articles/%v", artID), nil, 200)
	drama, _ := art["drama"].(map[string]any)
	if art["prompt_profile"] != llm.ProfileGlobalDramaWatch || drama == nil || drama["title"] != "contract bride Series" {
		t.Fatalf("article drama fields: %v / %v", art["prompt_profile"], art["drama"])
	}
	if w := c.do("GET", "/post/contract-bride", nil, "watch.test"); w.Code != 404 {
		t.Fatalf("draft must not be public: %d", w.Code)
	}

	// Signed preview: works without the JWT header, any theme, never indexable.
	c.json("GET", fmt.Sprintf("/api/v1/articles/%v/preview-url?theme=../../etc", artID), nil, 400)
	link := c.json("GET", fmt.Sprintf("/api/v1/articles/%v/preview-url?theme=wiki-guide", artID), nil, 200)["url"].(string)
	token := c.token
	c.token = ""
	defer func() { c.token = token }()
	w := c.do("GET", link, nil, "admin.local")
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, `data-theme="wiki-guide"`) || !strings.Contains(body, `content="noindex,nofollow"`) ||
		w.Header().Get("X-Robots-Tag") == "" || !strings.Contains(body, `"@type":"TVSeries"`) || !strings.Contains(body, `data-cta="end"`) {
		t.Fatalf("preview: %d %s", w.Code, body)
	}
	u, _ := url.Parse(link)
	q := u.Query()
	q.Set("sig", strings.Repeat("0", 64))
	if w := c.do("GET", u.Path+"?"+q.Encode(), nil, "admin.local"); w.Code != 403 {
		t.Errorf("tampered preview signature: %d", w.Code)
	}
	q = u.Query()
	q.Set("exp", "1")
	if w := c.do("GET", u.Path+"?"+q.Encode(), nil, "admin.local"); w.Code != 403 {
		t.Errorf("expired/altered preview: %d", w.Code)
	}
}
