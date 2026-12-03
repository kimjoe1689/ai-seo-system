package app

import (
	"net/http"
	"strings"
	"testing"

	"github.com/woo/ai-seo-system/internal/model"
	"github.com/woo/ai-seo-system/internal/service/blueprint"
	"github.com/woo/ai-seo-system/internal/service/imagegen"
	"github.com/woo/ai-seo-system/internal/service/kwclean"
)

func TestBlueprintApplyAndTopicPage(t *testing.T) {
	a, c := newTestApp(t)
	out := c.json("POST", "/api/v1/blueprints/apply", map[string]any{
		"blueprint": "cn-drama-fast",
		"domain":    "drama-fast.test",
		"name":      "Drama Fast",
		"cta_url":   "https://example.com/app",
		"keywords":  "契约新娘官网\n契约新娘在线版\n热门短剧下载\n正常词条",
	}, http.StatusCreated)
	site := out["site"].(map[string]any)
	if site["theme_name"] != "editorial-minimal" || site["image_style"] != imagegen.StyleMinimal {
		t.Fatalf("site = %#v", site)
	}
	if int(out["keywords_inserted"].(float64)) < 2 {
		t.Fatalf("expected keywords inserted, got %#v", out)
	}

	// Ensure a topic exists and is served on the tenant host.
	topics, err := a.Repos.Topics.List(uint(site["id"].(float64)))
	if err != nil || len(topics) == 0 {
		t.Fatalf("topics: %v %#v", err, topics)
	}
	w := c.do("GET", model.TopicPath(topics[0].Slug), nil, "drama-fast.test")
	if w.Code != http.StatusOK {
		t.Fatalf("topic page %d: %s", w.Code, w.Body.String())
	}
	sm := c.do("GET", "/sitemap.xml", nil, "drama-fast.test")
	if sm.Code != http.StatusOK || !strings.Contains(sm.Body.String(), "/topic/") {
		t.Fatalf("sitemap missing topic: %s", sm.Body.String())
	}
}

func TestImagegenAndKwcleanSmoke(t *testing.T) {
	if _, err := blueprint.Get("global-drama-pro"); err != nil {
		t.Fatal(err)
	}
	root := kwclean.ClusterRoot("某某短剧官网")
	if root == "某某短剧官网" {
		t.Fatalf("cluster root not stripped: %q", root)
	}
	r, err := imagegen.Render(imagegen.Request{Title: "Hello Cover", SiteName: "S", Style: imagegen.StyleTech, Seed: 42})
	if err != nil || len(r.PNG) < 500 {
		t.Fatalf("render: %v len=%d", err, len(r.PNG))
	}
}
