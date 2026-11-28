package app

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/woo/ai-seo-system/internal/model"
)

const (
	testMetaPixel   = "1234567890123456"
	testTikTokPixel = "C1ABCDEF23456789XX"
	testHeadCode    = `<meta name="baidu-site-verification" content="codeva-xyz">`
)

// Every theme gets the Discover robots directive, complete OpenGraph / Twitter
// cards, the ad pixels with CTA events, and forwards ad parameters to the CTA.
func TestSocialCardsPixelsAndAttribution(t *testing.T) {
	a, c := newTestApp(t)
	for _, theme := range []string{"default", "magazine", "cinema-dark", "wiki-guide", "editorial-minimal", "portal-grid"} {
		host := "px-" + theme + ".test"
		site := c.json("POST", "/api/v1/sites", map[string]any{
			"domain": host, "name": "PX " + theme, "theme_name": theme, "language": "en", "push_indexnow": false,
			"cta_url": "https://main.example/watch", "meta_pixel_id": testMetaPixel, "tiktok_pixel_id": strings.ToLower(testTikTokPixel),
			"custom_head_code": testHeadCode, "google_analytics_id": "G-TEST123",
		}, 201)
		if site["tiktok_pixel_id"] != testTikTokPixel || site["meta_pixel_id"] != testMetaPixel {
			t.Fatalf("%s: pixel ids not stored/normalised: %v", theme, site)
		}
		siteID := uint(site["id"].(float64))
		seedDramaArticles(t, a, siteID, "default")
		a.Repos.DB.Model(&model.Article{}).Where("site_id = ? AND slug = ?", siteID, "contract-bride-ending").
			Update("cover_image_url", "/media/cover.webp")

		get := func(path string) *httptest.ResponseRecorder {
			w := c.do("GET", path, nil, host)
			if w.Code != 200 {
				t.Fatalf("%s %s: %d", theme, path, w.Code)
			}
			return w
		}
		base := "http://" + host
		common := []string{
			`<meta name="robots" content="max-image-preview:large">`,
			`<meta property="og:type"`, `<meta property="og:title"`, `<meta property="og:description"`,
			`<meta property="og:url"`, `<meta property="og:site_name" content="PX ` + theme + `">`, `<meta property="og:image"`,
			`<meta name="twitter:card" content="summary_large_image">`, `<meta name="twitter:title"`,
			`<meta name="twitter:description"`, `<meta name="twitter:image"`,
			`<link rel="alternate" type="application/rss+xml"`,
			"fbq('init','" + testMetaPixel + "')", "fbq('track','PageView')", "ttq.load('" + testTikTokPixel + "')", "ttq.page()",
			"https://www.facebook.com/tr?id=" + testMetaPixel, testHeadCode, "googletagmanager.com/gtag/js?id=G-TEST123",
			"'Lead'", "'ClickButton'",
		}
		home := get("/").Body.String()
		for _, want := range append(common, `content="`+base+`/og-default.png"`, `<meta property="og:image:width" content="1200">`) {
			if !strings.Contains(home, want) {
				t.Errorf("%s home is missing %q", theme, want)
			}
		}
		art := get("/post/contract-bride-ending").Body.String()
		for _, want := range append(common,
			`<meta property="og:type" content="article">`,
			`<meta property="og:title" content="Contract Bride Ending Explained">`,
			`<meta name="twitter:image" content="`+base+`/media/cover.webp">`,
			`<meta property="article:published_time"`, `<meta property="article:tag" content="ceo">`,
			"'ViewContent'", `"page":"article"`, `"slug":"contract-bride-ending"`,
		) {
			if !strings.Contains(art, want) {
				t.Errorf("%s article is missing %q", theme, want)
			}
		}
		if strings.Count(art, `name="robots"`) != 2 {
			t.Errorf("%s: expected the page robots tag plus the max-image-preview tag", theme)
		}

		// Attribution: a cached plain page, then an ad click, then plain again.
		if strings.Contains(art, "fbclid") {
			t.Fatalf("%s: plain page must not carry click ids", theme)
		}
		w := get("/post/contract-bride-ending?utm_source=facebook&utm_campaign=spring&fbclid=FB123&gclid=G456&ref=x")
		ad := w.Body.String()
		for _, want := range []string{"utm_source=facebook", "utm_campaign=spring", "fbclid=FB123", "gclid=G456", "utm_content=mid", "utm_content=end", "utm_medium=seo"} {
			if !strings.Contains(ad, want) {
				t.Errorf("%s: CTA link is missing %q", theme, want)
			}
		}
		if strings.Contains(ad, "ref=x") || strings.Contains(ad, "utm_source="+host) {
			t.Errorf("%s: only attribution params may be forwarded, replacing the default source", theme)
		}
		if w.Header().Get("Cache-Control") != "private, no-store" {
			t.Errorf("%s: personalised page must not be cacheable: %q", theme, w.Header().Get("Cache-Control"))
		}
		if again := get("/post/contract-bride-ending").Body.String(); strings.Contains(again, "fbclid") || !strings.Contains(again, "utm_source="+host) {
			t.Errorf("%s: personalised CTA leaked into the shared page cache", theme)
		}
	}

	// The admin preview never fires pixels or custom code.
	list := c.json("GET", "/api/v1/articles?q=Contract", nil, 200)["items"].([]any)
	link := c.json("GET", fmt.Sprintf("/api/v1/articles/%v/preview-url", list[0].(map[string]any)["id"]), nil, 200)["url"].(string)
	if body := c.do("GET", link, nil, "admin.local").Body.String(); strings.Contains(body, "fbq(") || strings.Contains(body, "ttq.load") ||
		strings.Contains(body, "codeva-xyz") || !strings.Contains(body, `property="og:title"`) {
		t.Error("preview must render share tags but no tracking code")
	}

	// Invalid pixel / webhook / head code input is rejected.
	for _, bad := range []map[string]any{
		{"domain": "bad1.test", "meta_pixel_id": "12ab"},
		{"domain": "bad2.test", "tiktok_pixel_id": "x');alert(1);//"},
		{"domain": "bad3.test", "webhook_url": "ftp://hooks.example"},
		{"domain": "bad4.test", "custom_head_code": strings.Repeat("x", 20001)},
	} {
		c.json("POST", "/api/v1/sites", bad, 400)
	}
}

type rssDoc struct {
	Channel struct {
		Title string `xml:"title"`
		Items []struct {
			Title     string `xml:"title"`
			Link      string `xml:"link"`
			GUID      string `xml:"guid"`
			PubDate   string `xml:"pubDate"`
			Enclosure struct {
				URL string `xml:"url,attr"`
			} `xml:"enclosure"`
		} `xml:"item"`
	} `xml:"channel"`
}

type atomDoc struct {
	Title   string `xml:"title"`
	Entries []struct {
		Title string `xml:"title"`
		ID    string `xml:"id"`
	} `xml:"entry"`
}

func TestLLMsTxtFeedsAndOGImage(t *testing.T) {
	a, c := newTestApp(t)
	host := "geo.test"
	site := c.json("POST", "/api/v1/sites", map[string]any{
		"domain": host, "name": "Drama Lens", "theme_name": "wiki-guide", "language": "en", "push_indexnow": false,
		"tdk_description": "Short drama guides, endings and where to watch.",
	}, 201)
	siteID := uint(site["id"].(float64))
	seedDramaArticles(t, a, siteID, "global_drama_watch")
	a.Repos.DB.Model(&model.Article{}).Where("site_id = ? AND slug = ?", siteID, "contract-bride-ending").
		Update("cover_image_url", "https://cdn.example/cover.png")
	draft := &model.Article{SiteID: siteID, Slug: "secret-draft", Title: "Secret Draft", Status: model.ArticleDraft, ContentMarkdown: "x", ContentHTML: "<p>x</p>"}
	if err := a.Repos.Articles.Create(draft); err != nil {
		t.Fatal(err)
	}
	base := "http://" + host
	get := func(path string) *httptest.ResponseRecorder {
		w := c.do("GET", path, nil, host)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		return w
	}

	// ---- /llms.txt ----
	w := get("/llms.txt")
	llms := w.Body.String()
	if !strings.HasPrefix(w.Header().Get("Content-Type"), "text/plain") || !strings.HasPrefix(llms, "# Drama Lens\n\n> Short drama guides, endings and where to watch.\n") {
		t.Fatalf("llms.txt header:\n%s", llms)
	}
	for _, want := range []string{
		"## Categories", "- [Short Dramas](" + base + "/category/Short%20Dramas): 2",
		"## Latest articles",
		"- [Contract Bride Ending Explained](" + base + "/post/contract-bride-ending): A binge-worthy contract romance.",
		"- [Best CEO Vertical Dramas](" + base + "/post/best-ceo-dramas): Our favourite CEO dramas.",
		"## Optional", base + "/llms-full.txt",
	} {
		if !strings.Contains(llms, want) {
			t.Errorf("llms.txt is missing %q", want)
		}
	}
	if strings.Contains(llms, "Secret Draft") {
		t.Error("drafts must not be listed in llms.txt")
	}
	full := get("/llms-full.txt").Body.String()
	for _, want := range []string{"## Contract Bride Ending Explained", "- URL: " + base + "/post/contract-bride-ending", "### Quick Verdict", "**Q: Where to watch?**"} {
		if !strings.Contains(full, want) {
			t.Errorf("llms-full.txt is missing %q", want)
		}
	}
	if rb := get("/robots.txt").Body.String(); !strings.Contains(rb, base+"/llms.txt") {
		t.Errorf("robots.txt should point at llms.txt: %s", rb)
	}

	// ---- RSS / Atom ----
	w = get("/rss.xml")
	if !strings.HasPrefix(w.Header().Get("Content-Type"), "application/rss+xml") {
		t.Errorf("rss content type: %s", w.Header().Get("Content-Type"))
	}
	var rss rssDoc
	if err := xml.Unmarshal(w.Body.Bytes(), &rss); err != nil {
		t.Fatalf("rss is not valid XML: %v", err)
	}
	if len(rss.Channel.Items) != 2 || rss.Channel.Items[0].Link != base+"/post/contract-bride-ending" ||
		rss.Channel.Items[0].GUID != rss.Channel.Items[0].Link || rss.Channel.Items[0].Enclosure.URL != "https://cdn.example/cover.png" {
		t.Fatalf("rss items: %+v", rss.Channel.Items)
	}
	if _, err := time.Parse(time.RFC1123Z, rss.Channel.Items[0].PubDate); err != nil {
		t.Errorf("rss pubDate: %v", err)
	}
	if body := w.Body.String(); !strings.Contains(body, `<media:content url="https://cdn.example/cover.png" medium="image" type="image/png">`) ||
		!strings.Contains(body, `<atom:link href="`+base+`/rss.xml" rel="self"`) {
		t.Errorf("rss media / self link missing:\n%s", body)
	}
	w = get("/atom.xml")
	var atom atomDoc
	if err := xml.Unmarshal(w.Body.Bytes(), &atom); err != nil {
		t.Fatalf("atom is not valid XML: %v", err)
	}
	if len(atom.Entries) != 2 || atom.Entries[1].ID != base+"/post/best-ceo-dramas" {
		t.Fatalf("atom entries: %+v", atom.Entries)
	}

	// Publishing flushes the cached feeds and llms.txt.
	c.json("POST", fmt.Sprintf("/api/v1/articles/%d/publish", draft.ID), nil, 200)
	if !strings.Contains(get("/rss.xml").Body.String(), base+"/post/secret-draft") || !strings.Contains(get("/llms.txt").Body.String(), "Secret Draft") {
		t.Error("published article missing from the regenerated feed / llms.txt")
	}

	// ---- generated share card ----
	w = get("/og-default.png")
	img, err := png.Decode(bytes.NewReader(w.Body.Bytes()))
	if err != nil || w.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("og-default.png: %v %s", err, w.Header().Get("Content-Type"))
	}
	if b := img.Bounds(); b.Dx() != 1200 || b.Dy() != 630 {
		t.Errorf("og card size %v", b)
	}
}

func TestAICrawlerDashboard(t *testing.T) {
	_, c := newTestApp(t)
	site := c.json("POST", "/api/v1/sites", map[string]any{"domain": "bots.test", "push_indexnow": false}, 201)
	for _, ua := range []string{
		"Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; GPTBot/1.2; +https://openai.com/gptbot)",
		"Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; GPTBot/1.2; +https://openai.com/gptbot)",
		"Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; ClaudeBot/1.0; +claudebot@anthropic.com)",
		"Mozilla/5.0 (compatible; PerplexityBot/1.0; +https://perplexity.ai/perplexitybot)",
		"Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/120 Safari/537.36",
	} {
		req := httptest.NewRequest("GET", "/llms.txt", nil)
		req.Host = "bots.test"
		req.Header.Set("User-Agent", ua)
		c.router.ServeHTTP(httptest.NewRecorder(), req)
	}
	q := fmt.Sprintf("site_id=%v&days=7", site["id"])
	var bots map[string]any
	waitFor(t, "bot logs flushed", 10*time.Second, func() bool {
		bots = c.json("GET", "/api/v1/dashboard/bots?"+q, nil, 200)
		return bots["category_totals"].(map[string]any)["ai"].(float64) == 4
	})
	cats := bots["bot_categories"].(map[string]any)
	if cats["GPTBot"] != "ai" || cats["ClaudeBot"] != "ai" || cats["Googlebot"] != "search" ||
		bots["category_totals"].(map[string]any)["search"].(float64) != 1 {
		t.Errorf("bot categories: %v", bots)
	}
	series := bots["series"].([]any)
	if today := series[len(series)-1].(map[string]any)["categories"].(map[string]any); today["ai"].(float64) != 4 || today["search"].(float64) != 1 {
		t.Errorf("today's category split: %v", today)
	}
	ov := c.json("GET", "/api/v1/dashboard/overview?"+q, nil, 200)
	if ov["bot_hits_today"].(float64) != 5 || ov["bot_hits_by_category_today"].(map[string]any)["ai"].(float64) != 4 {
		t.Errorf("overview bot split: %v", ov)
	}
}

type hookCall struct {
	event string
	body  map[string]any
}

func TestSocialPackGenerationAndWebhook(t *testing.T) {
	llmSrv := fakeLLM(t)
	defer llmSrv.Close()
	var mu sync.Mutex
	var calls []hookCall
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body := map[string]any{}
		_ = json.Unmarshal(raw, &body)
		mu.Lock()
		calls = append(calls, hookCall{r.Header.Get("X-AISEO-Event"), body})
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer hook.Close()
	hookCalls := func() []hookCall {
		mu.Lock()
		defer mu.Unlock()
		return append([]hookCall(nil), calls...)
	}

	a, c := newTestApp(t)
	newDraft := func(siteID uint, slug string) uint {
		art := &model.Article{SiteID: siteID, Slug: slug, Title: "Contract Bride Ending", MetaDescription: "desc", Status: model.ArticleDraft,
			ContentMarkdown: "## Plot\n\nShe married a stranger.", ContentHTML: "<h2>Plot</h2><p>She married a stranger.</p>", Tags: "ceo,romance",
			Drama: &model.DramaMeta{Kind: model.DramaKindSeries, Title: "Contract Bride", Episodes: 72}}
		if err := a.Repos.Articles.Create(art); err != nil {
			t.Fatal(err)
		}
		return art.ID
	}

	cn := c.json("POST", "/api/v1/sites", map[string]any{
		"domain": "cn-social.test", "language": "zh-CN", "target_market": "cn", "push_indexnow": false,
		"auto_social": true, "webhook_url": hook.URL,
	}, 201)
	if cn["auto_social"] != true || cn["webhook_url"] != hook.URL {
		t.Fatalf("site distribution fields: %v", cn)
	}
	cnDraft := newDraft(uint(cn["id"].(float64)), "cn-draft")

	// No LLM configured yet: a clear 400 instead of a gateway error.
	c.json("POST", fmt.Sprintf("/api/v1/articles/%d/generate-social", cnDraft), nil, 400)
	c.json("PUT", "/api/v1/settings", map[string]any{"llm": map[string]any{"base_url": llmSrv.URL + "/v1", "api_key": "k", "model": "fake"}}, 200)

	// Manual generation on a draft: stored, no webhook, dateModified untouched.
	before := c.json("GET", fmt.Sprintf("/api/v1/articles/%d", cnDraft), nil, 200)["updated_at"]
	res := c.json("POST", fmt.Sprintf("/api/v1/articles/%d/generate-social", cnDraft), nil, 200)
	social := res["social"].(map[string]any)
	xhs := social["xiaohongshu"].(map[string]any)
	if social["market"] != "cn" || len(xhs["tags"].([]any)) != 8 || social["douyin_script"] == nil || social["zhihu_baijia"] == nil || social["x_thread"] != nil {
		t.Fatalf("cn social pack: %v", social)
	}
	stored := c.json("GET", fmt.Sprintf("/api/v1/articles/%d", cnDraft), nil, 200)
	if stored["social"] == nil || stored["updated_at"] != before {
		t.Errorf("social pack not stored or updated_at changed: %v -> %v", before, stored["updated_at"])
	}

	// Publishing an article that already has a pack notifies the webhook immediately.
	c.json("POST", fmt.Sprintf("/api/v1/articles/%d/publish", cnDraft), nil, 200)
	waitFor(t, "article.published webhook", 10*time.Second, func() bool { return len(hookCalls()) == 1 })
	first := hookCalls()[0]
	art := first.body["article"].(map[string]any)
	snippets := first.body["social_snippets"].(map[string]any)
	if first.event != "article.published" || first.body["event"] != "article.published" || art["url"] != "http://cn-social.test/post/cn-draft" ||
		art["meta_description"] != "desc" || art["published_at"] == nil || first.body["timestamp"] == nil ||
		snippets["xiaohongshu"] == "" || snippets["douyin_script"] == "" || snippets["shorts_script"] != "" ||
		first.body["social_pack"].(map[string]any)["xiaohongshu"] == nil ||
		art["drama"].(map[string]any)["episodes"].(float64) != 72 {
		t.Errorf("article.published payload: %v", first.body)
	}

	// Global site: publishing without a pack generates one, then fires social.generated.
	gl := c.json("POST", "/api/v1/sites", map[string]any{
		"domain": "global-social.test", "language": "en", "target_market": "global", "push_indexnow": false,
		"auto_social": true, "webhook_url": hook.URL,
	}, 201)
	glDraft := newDraft(uint(gl["id"].(float64)), "global-draft")
	c.json("POST", fmt.Sprintf("/api/v1/articles/%d/publish", glDraft), nil, 200)
	waitFor(t, "social.generated webhook", 10*time.Second, func() bool { return len(hookCalls()) == 2 })
	second := hookCalls()[1]
	pack, _ := second.body["social_pack"].(map[string]any)
	sn, _ := second.body["social_snippets"].(map[string]any)
	if second.event != "social.generated" || pack == nil || pack["market"] != "global" || sn == nil ||
		len(sn["x_thread"].([]any)) != 3 || sn["reddit_post"] == "" || sn["pinterest_pin"] == "" || sn["shorts_script"] == "" {
		t.Fatalf("social.generated payload: %v", second.body)
	}
	if thread := fmt.Sprint(sn["x_thread"]); strings.Contains(thread, "{link}") || !strings.Contains(thread, "http://global-social.test/post/global-draft") {
		t.Errorf("x_thread link not filled: %s", thread)
	}
	if got := c.json("GET", fmt.Sprintf("/api/v1/articles/%d", glDraft), nil, 200); got["social"] == nil {
		t.Error("auto-generated pack not stored")
	}
	waitFor(t, "webhook push log", 5*time.Second, func() bool {
		logs := c.json("GET", fmt.Sprintf("/api/v1/push-logs?article_id=%d", glDraft), nil, 200)["items"].([]any)
		for _, l := range logs {
			if m := l.(map[string]any); m["engine"] == "webhook" && m["success"] == true {
				return true
			}
		}
		return false
	})
}
