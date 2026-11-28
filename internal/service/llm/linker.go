package llm

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/woo/ai-seo-system/internal/model"
)

// LinkTarget is a published article of the same site that can be linked to,
// identified by the keyword it targets.
type LinkTarget struct {
	Keyword string
	Slug    string
}

var protectedRe = regexp.MustCompile("!?\\[[^\\]]*\\]\\([^)]*\\)|`[^`]*`|<https?://[^>]*>|https?://\\S+")

type span struct{ s, e int }

func protectedSpans(line string) []span {
	var out []span
	for _, m := range protectedRe.FindAllStringIndex(line, -1) {
		out = append(out, span{m[0], m[1]})
	}
	return out
}

func overlaps(spans []span, s, e int) bool {
	for _, sp := range spans {
		if s < sp.e && e > sp.s {
			return true
		}
	}
	return false
}

func isWordRune(r rune) bool { return r < utf8.RuneSelf && (unicode.IsLetter(r) || unicode.IsDigit(r)) }

// boundaryOK prevents linking "car" inside "carpet" for ASCII keywords. CJK
// keywords have no word boundaries, so they always pass.
func boundaryOK(line string, s, e int) bool {
	first, _ := utf8.DecodeRuneInString(line[s:e])
	if isWordRune(first) && s > 0 {
		prev, _ := utf8.DecodeLastRuneInString(line[:s])
		if isWordRune(prev) {
			return false
		}
	}
	last, _ := utf8.DecodeLastRuneInString(line[s:e])
	if isWordRune(last) && e < len(line) {
		next, _ := utf8.DecodeRuneInString(line[e:])
		if isWordRune(next) {
			return false
		}
	}
	return true
}

// InsertInternalLinks links the first natural occurrence of each target
// keyword in the markdown body to the target article. Headings, code blocks,
// tables, existing links and URLs are left untouched. At most `max` links are
// inserted and each target is linked once.
func InsertInternalLinks(markdown string, targets []LinkTarget, max int) (string, int) {
	if max <= 0 || len(targets) == 0 {
		return markdown, 0
	}
	lines := strings.Split(markdown, "\n")

	// Which lines are eligible for linking.
	eligible := make([]bool, len(lines))
	inFence := false
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			inFence = !inFence
			continue
		}
		if inFence || t == "" || strings.HasPrefix(t, "#") || strings.HasPrefix(t, "|") || strings.HasPrefix(t, "    ") {
			continue
		}
		eligible[i] = true
	}

	sorted := append([]LinkTarget(nil), targets...)
	sort.SliceStable(sorted, func(i, j int) bool { return len(sorted[i].Keyword) > len(sorted[j].Keyword) })

	count := 0
	usedSlug := map[string]bool{}
	for _, tg := range sorted {
		if count >= max {
			break
		}
		kw := strings.TrimSpace(tg.Keyword)
		if kw == "" || tg.Slug == "" || usedSlug[tg.Slug] {
			continue
		}
		re, err := regexp.Compile("(?i)" + regexp.QuoteMeta(kw))
		if err != nil {
			continue
		}
		url := model.ArticlePath(tg.Slug)
		done := false
		for i := 0; i < len(lines) && !done; i++ {
			if !eligible[i] {
				continue
			}
			line := lines[i]
			spans := protectedSpans(line)
			for _, m := range re.FindAllStringIndex(line, -1) {
				if overlaps(spans, m[0], m[1]) || !boundaryOK(line, m[0], m[1]) {
					continue
				}
				lines[i] = line[:m[0]] + "[" + line[m[0]:m[1]] + "](" + url + ")" + line[m[1]:]
				usedSlug[tg.Slug] = true
				count++
				done = true
				break
			}
		}
	}
	return strings.Join(lines, "\n"), count
}
