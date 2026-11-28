package seo

import (
	"html"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	// Container tags change the nesting depth; h2 / p are split candidates.
	blockTagRe = regexp.MustCompile(`(?i)<(/?)(blockquote|ul|ol|table|pre|div|details|dl|h2|p)\b[^>]*>`)
	h2Re       = regexp.MustCompile(`(?is)<h2 id="([^"]+)">(.*?)</h2>`)
	tagRe      = regexp.MustCompile(`(?s)<[^>]+>`)
)

// splitForCTA cuts article HTML at a top-level block boundary close to
// ratio (0..1) of its length so a call-to-action can be injected mid-article.
// It prefers the start of an <h2> section and falls back to the end of a
// top-level paragraph. after is empty when no sensible split point exists.
func splitForCTA(body string, ratio float64) (before, after string) {
	n := len(body)
	if n == 0 {
		return body, ""
	}
	var headings, paragraphs []int
	depth := 0
	for _, m := range blockTagRe.FindAllStringSubmatchIndex(body, -1) {
		closing := m[3] > m[2]
		name := strings.ToLower(body[m[4]:m[5]])
		switch name {
		case "h2":
			if !closing && depth == 0 {
				headings = append(headings, m[0])
			}
		case "p":
			if closing && depth == 0 {
				paragraphs = append(paragraphs, m[1])
			}
		default:
			if closing {
				if depth > 0 {
					depth--
				}
			} else {
				depth++
			}
		}
	}
	target := int(float64(n) * ratio)
	pick := func(cands []int, lo, hi float64) int {
		best := -1
		for _, c := range cands {
			if c < int(float64(n)*lo) || c > int(float64(n)*hi) {
				continue
			}
			if best < 0 || abs(c-target) < abs(best-target) {
				best = c
			}
		}
		return best
	}
	at := pick(headings, 0.2, 0.7)
	if at < 0 {
		at = pick(paragraphs, 0.2, 0.75)
	}
	if at < 0 {
		return body, ""
	}
	return body[:at], body[at:]
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

type TOCItem struct {
	ID   string
	Text string
}

// extractTOC lists the H2 headings (goldmark auto heading IDs) of an article.
func extractTOC(body string) []TOCItem {
	var out []TOCItem
	for _, m := range h2Re.FindAllStringSubmatch(body, -1) {
		text := strings.TrimSpace(html.UnescapeString(tagRe.ReplaceAllString(m[2], "")))
		if text != "" {
			out = append(out, TOCItem{ID: html.UnescapeString(m[1]), Text: text})
		}
	}
	return out
}

// readMinutes estimates reading time: ~400 CJK characters or ~230 words per minute.
func readMinutes(body, lang string) int {
	text := tagRe.ReplaceAllString(body, " ")
	var n int
	if isCJKLang(lang) {
		for _, r := range text {
			if unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r) {
				n++
			}
		}
		n /= 400
	} else {
		n = len(strings.Fields(text)) / 230
	}
	if n < 1 {
		return 1
	}
	return n
}

func isCJKLang(lang string) bool {
	l := strings.ToLower(lang)
	return strings.HasPrefix(l, "zh") || strings.HasPrefix(l, "ja") || strings.HasPrefix(l, "ko")
}

// hue maps a string to a stable colour hue for poster placeholders.
func hue(s string) int {
	h := uint32(2166136261)
	for i := 0; i < len(s); i++ {
		h ^= uint32(s[i])
		h *= 16777619
	}
	return int(h % 360)
}

// initial returns the first letter of a title for poster placeholders.
func initial(s string) string {
	s = strings.TrimLeft(s, " 《\"'“‘[(（")
	r, _ := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError {
		return "?"
	}
	return strings.ToUpper(string(r))
}
