package llm

import (
	"strings"
	"testing"
)

func TestInsertInternalLinks(t *testing.T) {
	md := "Intro about technical seo and Technical SEO again.\n\n## technical seo heading\n\n" +
		"Already [technical seo](/x) linked, and `technical seo` in code.\n\n```\ntechnical seo in fence\n```\n\n" +
		"We love carpet cleaning, and also car insurance.\n"
	targets := []LinkTarget{
		{Keyword: "technical seo", Slug: "technical-seo"},
		{Keyword: "car", Slug: "car"}, // must not match "carpet"
		{Keyword: "car insurance", Slug: "car-insurance"},
		{Keyword: "missing phrase", Slug: "missing"},
	}
	out, n := InsertInternalLinks(md, targets, 5)
	if n != 2 {
		t.Fatalf("expected 2 links, got %d\n%s", n, out)
	}
	if !strings.Contains(out, "[technical seo](/post/technical-seo) and Technical SEO again") {
		t.Errorf("first plain occurrence should be linked:\n%s", out)
	}
	if !strings.Contains(out, "[car insurance](/post/car-insurance)") {
		t.Errorf("car insurance should be linked:\n%s", out)
	}
	if strings.Contains(out, "[car](/post/car)") || strings.Contains(out, "[car]pet") {
		t.Errorf("must not link inside carpet:\n%s", out)
	}
	if !strings.Contains(out, "## technical seo heading") || !strings.Contains(out, "technical seo in fence") {
		t.Errorf("headings and fences must be untouched:\n%s", out)
	}
}

func TestInsertInternalLinksCJKAndMax(t *testing.T) {
	md := "了解站群运营的基础知识,以及长尾关键词的选择方法。"
	targets := []LinkTarget{{"站群运营", "zhanqun"}, {"长尾关键词", "longtail"}}
	out, n := InsertInternalLinks(md, targets, 2)
	if n != 2 || !strings.Contains(out, "[站群运营](/post/zhanqun)") || !strings.Contains(out, "[长尾关键词](/post/longtail)") {
		t.Fatalf("n=%d out=%s", n, out)
	}
	// max is honoured; the longer keyword wins.
	out, n = InsertInternalLinks(md, targets, 1)
	if n != 1 || !strings.Contains(out, "[长尾关键词](/post/longtail)") || strings.Contains(out, "/post/zhanqun") {
		t.Fatalf("max=1: n=%d out=%s", n, out)
	}
}

func TestExtractJSON(t *testing.T) {
	var v struct {
		A int `json:"a"`
	}
	for _, in := range []string{
		`{"a":1}`,
		"```json\n{\"a\":1}\n```",
		"Sure! Here you go:\n{\"a\": 1}\nHope it helps",
	} {
		v.A = 0
		if err := ExtractJSON(in, &v); err != nil || v.A != 1 {
			t.Errorf("input %q: err=%v a=%d", in, err, v.A)
		}
	}
	if err := ExtractJSON("no json here", &v); err == nil {
		t.Error("expected error")
	}
}

func TestSlugifyAndCleanMarkdown(t *testing.T) {
	if got := Slugify("  How To: Fix SEO -- Issues!! "); got != "how-to-fix-seo-issues" {
		t.Errorf("slug = %q", got)
	}
	if Slugify("站群") != "" {
		t.Error("pure CJK should give empty slug")
	}
	got := CleanMarkdown("```markdown\n# Title\n\nBody text\n```")
	if got != "Body text" {
		t.Errorf("clean = %q", got)
	}
}

func TestRenderMarkdownStripsRawHTML(t *testing.T) {
	html, err := RenderMarkdown("## Hi\n\n<script>alert(1)</script>\n\n| a | b |\n|---|---|\n| 1 | 2 |\n")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(html, "<script>") {
		t.Errorf("raw html leaked: %s", html)
	}
	if !strings.Contains(html, "<table>") || !strings.Contains(html, `<h2 id="hi">`) {
		t.Errorf("unexpected html: %s", html)
	}
}
