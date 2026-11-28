package scheduler

import (
	"encoding/json"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/woo/ai-seo-system/internal/model"
)

func keysOf(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func TestWebhookPayloadSchema(t *testing.T) {
	published := time.Date(2026, 11, 28, 20, 0, 0, 123456789, time.FixedZone("CST", 8*3600))
	site := &model.Site{Domain: "example.com", Name: "Example", Language: "en", TargetMarket: "global"}
	site.ID = 1
	pack := &model.SocialPack{
		Market:       "global",
		ShortsScript: &model.VideoScript{Hook: "She signed it.", Body: "Then he smiled.", Ending: "Search the title {link}", Hashtags: []string{"#drama"}},
		RedditPost:   &model.RedditPost{Subreddit: "r/CDrama", Title: "Ending explained", Body: "Full recap: {link}"},
		PinterestPin: &model.PinterestPin{Title: "Pin", Description: "Desc", Keywords: []string{"ceo", "romance"}},
		XThread:      []string{"one", "two", "three {link}"},
	}
	art := &model.Article{Title: "Contract Bride", Slug: "contract-bride", MetaDescription: "desc", CoverImageURL: "https://cdn/x.jpg",
		Tags: "ceo, romance", PublishedAt: &published, Social: pack}
	art.ID = 101

	p := buildWebhookPayload(EventArticlePublished, site, art, "https://example.com/post/contract-bride")
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}

	if got, want := keysOf(body), []string{"article", "event", "site", "social_pack", "social_snippets", "timestamp"}; !reflect.DeepEqual(got, want) {
		t.Errorf("top-level keys = %v", got)
	}
	if _, err := time.Parse(time.RFC3339, body["timestamp"].(string)); err != nil || !strings.HasSuffix(body["timestamp"].(string), "Z") {
		t.Errorf("timestamp = %v", body["timestamp"])
	}
	s := body["site"].(map[string]any)
	if s["id"].(float64) != 1 || s["domain"] != "example.com" || s["name"] != "Example" || s["target_market"] != "global" {
		t.Errorf("site = %v", s)
	}
	a := body["article"].(map[string]any)
	if a["id"].(float64) != 101 || a["url"] != "https://example.com/post/contract-bride" || a["meta_description"] != "desc" ||
		a["cover_image_url"] != "https://cdn/x.jpg" || a["published_at"] != "2026-11-28T12:00:00Z" {
		t.Errorf("article = %v", a)
	}

	sn := body["social_snippets"].(map[string]any)
	want := []string{"douyin_script", "pinterest_pin", "reddit_post", "shorts_script", "x_thread", "xiaohongshu", "zhihu_baijia"}
	if got := keysOf(sn); !reflect.DeepEqual(got, want) {
		t.Errorf("social_snippets keys = %v", got)
	}
	if sn["xiaohongshu"] != "" || sn["douyin_script"] != "" {
		t.Errorf("other-market platforms should be empty strings: %v", sn)
	}
	if sn["reddit_post"] != "Ending explained\n\nFull recap: https://example.com/post/contract-bride" {
		t.Errorf("reddit_post = %q", sn["reddit_post"])
	}
	if !strings.HasPrefix(sn["shorts_script"].(string), "[Hook]\nShe signed it.") || !strings.HasSuffix(sn["shorts_script"].(string), "#drama") {
		t.Errorf("shorts_script = %q", sn["shorts_script"])
	}
	if sn["pinterest_pin"] != "Pin\n\nDesc\n\nceo, romance" {
		t.Errorf("pinterest_pin = %q", sn["pinterest_pin"])
	}
	thread := sn["x_thread"].([]any)
	if len(thread) != 3 || thread[2] != "three https://example.com/post/contract-bride" {
		t.Errorf("x_thread = %v", thread)
	}
	if strings.Contains(string(raw), "{link}") {
		t.Error("link placeholder left in payload")
	}
	if pack.XThread[2] != "three {link}" || pack.RedditPost.Body != "Full recap: {link}" {
		t.Error("stored pack was mutated")
	}
	if sp := body["social_pack"].(map[string]any); sp["reddit_post"].(map[string]any)["subreddit"] != "r/CDrama" {
		t.Errorf("social_pack = %v", sp)
	}
}

func TestWebhookPayloadWithoutSocial(t *testing.T) {
	site := &model.Site{Domain: "a.cn", Language: "zh-CN", TargetMarket: "cn"}
	art := &model.Article{Title: "t", Slug: "s"}
	raw, _ := json.Marshal(buildWebhookPayload(EventArticlePublished, site, art, "https://a.cn/post/s"))
	var body map[string]any
	_ = json.Unmarshal(raw, &body)
	sn := body["social_snippets"].(map[string]any)
	if len(sn) != 7 || sn["xiaohongshu"] != "" {
		t.Errorf("social_snippets = %v", sn)
	}
	if th, ok := sn["x_thread"].([]any); !ok || len(th) != 0 {
		t.Errorf("x_thread should be an empty array, got %v", sn["x_thread"])
	}
	if body["social_pack"] != nil || body["article"].(map[string]any)["published_at"] != nil {
		t.Errorf("payload = %v", body)
	}
}
