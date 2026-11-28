package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/woo/ai-seo-system/internal/model"
)

func TestProfilesCatalog(t *testing.T) {
	if len(Profiles()) != 5 || Profiles()[0].ID != ProfileDefault {
		t.Fatalf("profiles: %+v", Profiles())
	}
	for _, id := range []string{ProfileCNDramaGuide, ProfileCNDramaListicle, ProfileGlobalDramaWatch, ProfileGlobalDramaListicle} {
		p := GetProfile(id)
		if p.ID != id || !p.IsDrama() || p.Market == "" || p.outline == "" || p.body == "" || p.faq == "" {
			t.Errorf("profile %s incomplete: %+v", id, p)
		}
	}
	if GetProfile("nope").ID != ProfileDefault || IsProfile("nope") {
		t.Error("unknown profile must fall back to default")
	}
}

// Each drama profile must carry its market-specific structure into the prompts.
func TestDramaProfilePrompts(t *testing.T) {
	cases := []struct {
		id       string
		lang     string
		outline  []string
		body     []string
		meta     []string
		maxFAQ   int
		dramaKey string
	}{
		{ProfileCNDramaGuide, "zh-CN",
			[]string{"剧集基础档案", "剧情梗概", "看点", "角色与演员", "结局解析", "适合人群"},
			[]string{"120 字以内", "Markdown 表格", "题材 / 集数 / 核心标签 / 看点指数", "剧透预警", "广告法极限词", "盗版"},
			[]string{"恰好 4 个", "大结局是什么", "在哪里可以看正版", `"episodes"`}, 4, `"cast"`},
		{ProfileCNDramaListicle, "zh-CN",
			[]string{"快速推荐榜单", "核心设定", "推荐理由", "名场面亮点", "选剧建议"},
			[]string{"剧名 / 题材 / 集数 / 推荐指数", "以平台为准"},
			[]string{`"items"`}, 5, `"items"`},
		{ProfileGlobalDramaWatch, "en",
			[]string{"Quick Verdict", "Plot Synopsis", "Where to Watch & Episode Guide", "Cast & Characters", "Ending Explained", "Similar Vertical Dramas"},
			[]string{"at most 50 words", "Platform | Episodes", "Spoiler Alert", "vertical drama", "binge-worthy", "cliffhanger", "trope", "E-E-A-T"},
			[]string{"People-Also-Ask", `"platforms"`}, 5, `"tropes"`},
		{ProfileGlobalDramaListicle, "en",
			[]string{"Quick Comparison", "Why It's Binge-Worthy", "Pricing & Coins", "How to Pick"},
			[]string{"Title | Trope | Where to Watch | Rating", "editorial score"},
			[]string{`"items"`}, 5, `"items"`},
	}
	for _, tc := range cases {
		p := GetProfile(tc.id)
		check := func(step, prompt string, want []string) {
			for _, w := range want {
				if !strings.Contains(prompt, w) {
					t.Errorf("%s %s prompt is missing %q", tc.id, step, w)
				}
			}
		}
		check("outline", promptOutline(p, "kw", "informational", tc.lang, "Site"), append(tc.outline, `Primary keyword: "kw"`, "Create an SEO article plan"))
		check("body", promptBody(p, "kw", "informational", tc.lang, "Title", "## A\n"), append(tc.body, "Write the complete article", "no raw HTML"))
		check("meta", promptMetaFAQ(p, "kw", "Title", tc.lang, "excerpt"), append(tc.meta, "meta_description", tc.dramaKey))
		if p.maxFAQ != tc.maxFAQ {
			t.Errorf("%s maxFAQ = %d", tc.id, p.maxFAQ)
		}
	}
	// The generic profile keeps the original prompt and asks for no drama data.
	if m := promptMetaFAQ(GetProfile(""), "kw", "T", "en", "x"); strings.Contains(m, `"drama"`) {
		t.Error("default profile must not request drama facts")
	}
}

func TestSystemPromptMarketAndBannedPhrases(t *testing.T) {
	cn := systemPrompt(GetProfile(ProfileCNDramaGuide), model.MarketCN)
	global := systemPrompt(GetProfile(ProfileGlobalDramaWatch), model.MarketGlobal)
	for _, w := range []string{"总而言之", "不可否认", "在当今快节奏的社会", "In today's fast-paced world", "delve into", "tapestry"} {
		if !strings.Contains(cn, w) || !strings.Contains(global, w) {
			t.Errorf("system prompt should ban %q", w)
		}
	}
	if !strings.Contains(cn, "Baidu") || !strings.Contains(global, "Google") || !strings.Contains(cn, "short dramas") {
		t.Errorf("market hints missing:\n%s\n%s", cn, global)
	}
}

func TestScrubAIPhrases(t *testing.T) {
	in := "总而言之，这部剧值得看。不可否认，节奏很快。\n\nIn today's fast-paced world, short dramas win. " +
		"Let us delve into the plot. It delves into revenge and a rich tapestry of tropes. it's worth noting that the finale lands."
	out := ScrubAIPhrases(in)
	for _, bad := range []string{"总而言之", "不可否认", "fast-paced", "delve", "tapestry", "worth noting"} {
		if strings.Contains(strings.ToLower(out), strings.ToLower(bad)) {
			t.Errorf("%q not scrubbed: %s", bad, out)
		}
	}
	for _, want := range []string{"这部剧值得看。节奏很快。", "Short dramas win.", "explore the plot", "It explores revenge and a mix of tropes", "The finale lands."} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
}

func TestDropPiracyLines(t *testing.T) {
	md := "## 在哪看\n\n请在官方正版 App 观看。\n\n全集百度网盘链接在这里\n\n| Platform | Episodes |\n|---|---|\n| ReelShort | 80 |\n| Free download site | 80 |\n"
	out, n := DropPiracyLines(md)
	if n != 2 || strings.Contains(out, "网盘") || strings.Contains(out, "Free download") || !strings.Contains(out, "| ReelShort | 80 |") {
		t.Fatalf("n=%d\n%s", n, out)
	}
}

// fakeChat answers the three pipeline steps for the drama profile test.
func fakeChat(t *testing.T, replies func(prompt string) string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct{ Role, Content string } `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]string{"role": "assistant", "content": replies(req.Messages[len(req.Messages)-1].Content)}}},
		})
	}))
}

func TestGenerateArticleDramaProfile(t *testing.T) {
	srv := fakeChat(t, func(prompt string) string {
		switch {
		case strings.Contains(prompt, "Create an SEO article plan"):
			return `{"title":"《闪婚老公》大结局解析","slug":"flash-marriage-ending","tags":["甜宠","豪门"],"sections":[{"h2":"剧集基础档案","h3":[]},{"h2":"结局解析","h3":[]}]}`
		case strings.Contains(prompt, "Write the complete article"):
			return "总而言之，《闪婚老公》是一部节奏很快的甜宠短剧。\n\n## 剧集基础档案\n\n| 项目 | 内容 |\n|---|---|\n| 题材 | 甜宠 |\n| 集数 | 80 |\n\n" +
				strings.Repeat("女主在婚礼当天被换婚，意外闪婚神秘总裁，剧情反转不断。", 6) +
				"\n\n全集资源百度网盘免费下载\n\n## 结局解析\n\n> ⚠️ 剧透预警：以下内容涉及大结局。\n\n两人最终公开身份。"
		default:
			return `{"meta_description":"《闪婚老公》大结局解析。","faqs":[` +
				`{"question":"《闪婚老公》大结局是什么？","answer":"男女主公开身份并举办婚礼。"},` +
				`{"question":"《闪婚老公》在哪里可以看正版？","answer":"在官方授权的短剧 App 观看。"},` +
				`{"question":"《闪婚老公》一共多少集？","answer":"共 80 集。"},` +
				`{"question":"《闪婚老公》男主是谁演的？","answer":"以官方公布为准。"},` +
				`{"question":"第五个问题？","answer":"应被截断。"}],` +
				`"drama":{"title":"闪婚老公","genres":["甜宠","豪门",""],"episodes":80,"cast":["演员甲"],"platforms":["官方 App","网盘资源"],"tropes":["先婚后爱"],"summary":"不可否认，这是一部节奏极快的先婚后爱短剧。"}}`
		}
	})
	defer srv.Close()

	client := NewClient(Config{BaseURL: srv.URL, APIKey: "k", Model: "m"})
	out, err := (&Generator{Client: client}).GenerateArticle(context.Background(), ArticleInput{
		Keyword: "闪婚老公大结局", Language: "zh-CN", SiteName: "短剧站", Profile: ProfileCNDramaGuide, Market: model.MarketCN,
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Profile != ProfileCNDramaGuide || len(out.FAQs) != 4 {
		t.Fatalf("profile=%s faqs=%d", out.Profile, len(out.FAQs))
	}
	if strings.Contains(out.Markdown, "总而言之") || strings.Contains(out.Markdown, "网盘") {
		t.Errorf("markdown not cleaned:\n%s", out.Markdown)
	}
	if !strings.Contains(out.HTML, "<table>") || !strings.Contains(out.HTML, "剧透预警") {
		t.Errorf("html missing table / spoiler warning:\n%s", out.HTML)
	}
	d := out.Drama
	if d == nil || d.Kind != model.DramaKindSeries || d.Title != "闪婚老公" || d.Episodes != 80 ||
		len(d.Genres) != 2 || len(d.Platforms) != 1 || strings.Contains(d.Summary, "不可否认") {
		t.Fatalf("drama meta: %+v", d)
	}
}
