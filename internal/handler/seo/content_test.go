package seo

import (
	"net/url"
	"strings"
	"testing"
)

func TestSplitForCTAPrefersSectionStart(t *testing.T) {
	para := "<p>" + strings.Repeat("word ", 40) + "</p>\n"
	body := para + `<h2 id="a">A</h2>` + "\n" + para + para + `<h2 id="b">B</h2>` + "\n" + para +
		"<blockquote>\n" + para + "</blockquote>\n" + para + `<h2 id="c">C</h2>` + "\n" + para + para
	before, after := splitForCTA(body, 0.4)
	if before+after != body || !strings.HasPrefix(after, `<h2 id="b">`) {
		t.Fatalf("split at wrong place: after starts with %.30q", after)
	}
}

func TestSplitForCTAFallsBackToTopLevelParagraph(t *testing.T) {
	para := "<p>" + strings.Repeat("x ", 50) + "</p>\n"
	quote := "<blockquote>\n" + para + para + para + "</blockquote>\n"
	body := para + quote + para + para + para + para
	before, after := splitForCTA(body, 0.4)
	if after == "" || before+after != body {
		t.Fatal("expected a paragraph split")
	}
	if strings.Count(before, "<blockquote>") != strings.Count(before, "</blockquote>") {
		t.Errorf("split inside a blockquote:\n%s", before)
	}
	if b, a := splitForCTA("<p>short</p>\n", 0.4); a != "" || b == "" {
		t.Error("a single paragraph must not be split")
	}
}

func TestExtractTOCAndReadMinutes(t *testing.T) {
	body := `<h2 id="plot">Plot &amp; <em>Story</em></h2><p>x</p><h3 id="sub">Sub</h3><h2 id="结局">结局解析</h2>`
	toc := extractTOC(body)
	if len(toc) != 2 || toc[0].ID != "plot" || toc[0].Text != "Plot & Story" || toc[1].Text != "结局解析" {
		t.Fatalf("toc: %+v", toc)
	}
	if n := readMinutes("<p>"+strings.Repeat("word ", 1000)+"</p>", "en"); n != 4 {
		t.Errorf("en minutes = %d", n)
	}
	if n := readMinutes("<p>"+strings.Repeat("剧情", 600)+"</p>", "zh-CN"); n != 3 {
		t.Errorf("zh minutes = %d", n)
	}
}

func TestCTALink(t *testing.T) {
	got := ctaLink("https://main.example/watch?id=7", "drama.example", "mid", nil)
	for _, want := range []string{"id=7", "utm_source=drama.example", "utm_medium=seo", "utm_campaign=cta", "utm_content=mid"} {
		if !strings.Contains(got, want) {
			t.Errorf("%s missing %s", got, want)
		}
	}
	if got := ctaLink("https://x.test/?utm_source=own", "d", "end", nil); got != "https://x.test/?utm_source=own" {
		t.Errorf("existing UTM must be kept: %s", got)
	}
}

func TestCTALinkAttributionPassthrough(t *testing.T) {
	visitor := attributionParams(url.Values{
		"utm_source": {"facebook"}, "utm_campaign": {"spring_sale"}, "fbclid": {"IwAR0abc"}, "gclid": {"Cj0K"},
		"ttclid": {"bad\nvalue"}, "utm_term": {"not forwarded"}, "ref": {"x"},
	})
	if visitor.Get("ttclid") != "" || visitor.Get("utm_term") != "" || visitor.Get("ref") != "" {
		t.Fatalf("unexpected params forwarded: %v", visitor)
	}
	u, _ := url.Parse(ctaLink("https://main.example/watch?id=7", "drama.example", "mid", visitor))
	q := u.Query()
	for k, want := range map[string]string{
		"id": "7", "utm_source": "facebook", "utm_campaign": "spring_sale", "fbclid": "IwAR0abc", "gclid": "Cj0K",
		"utm_medium": "seo", "utm_content": "mid", // defaults the visitor did not override stay
	} {
		if q.Get(k) != want {
			t.Errorf("%s = %q, want %q (%s)", k, q.Get(k), want, u)
		}
	}

	// Parameters written into the configured CTA URL are never overridden.
	u, _ = url.Parse(ctaLink("https://main.example/?utm_source=partner&utm_campaign=fixed", "d", "end", visitor))
	q = u.Query()
	if q.Get("utm_source") != "partner" || q.Get("utm_campaign") != "fixed" || q.Get("fbclid") != "IwAR0abc" || q.Get("utm_content") != "" {
		t.Errorf("configured params must win: %s", u)
	}
	if attributionParams(url.Values{"gclid": {strings.Repeat("a", 600)}}) != nil {
		t.Error("oversized values must be ignored")
	}
}
