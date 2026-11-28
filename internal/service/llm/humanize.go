package llm

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The prompt already forbids these phrases; this pass catches what slips
// through. Only rewrites that keep the sentence grammatical are applied.
var (
	cnFillerRe = regexp.MustCompile(`(总而言之|综上所述|不可否认|毋庸置疑|值得一提的是|在当今快节奏的社会[中里]?|随着科技的不断发展)[，,：:]\s*`)
	// Sentence openers whose removal leaves a complete sentence (next letter is re-capitalised).
	enOpenerRe = regexp.MustCompile(`(?i)\b(?:in today['’]s fast-paced (?:world|society)|in conclusion|it['’]s important to note that|in the ever-evolving (?:world|landscape) of [a-z -]+?),\s*([a-z])`)
	enNoteRe   = regexp.MustCompile(`(?i)\bit['’]s (?:important|worth) (?:to note|noting) that\s+([a-z])`)
	delveRe    = regexp.MustCompile(`(?i)\bdelv(e|es|ed|ing) (?:deep )?into\b`)
	tapestryRe = regexp.MustCompile(`(?i)\b(?:a )?rich tapestry of\b|\btapestry of\b`)

	piracyRe = regexp.MustCompile(`(?i)网盘|百度云|免费下载|全集下载|资源链接|资源分享|迅雷|磁力|破解版|破解\s*vip|盗版资源|torrent|magnet link|free download|download (?:it )?for free|mod(?:ded)? apk|123movies|dramacool|kissasian`)
)

var delveForms = map[string]string{"e": "explore", "es": "explores", "ed": "explored", "ing": "exploring"}

// ScrubAIPhrases removes common AI-tone clichés from generated markdown.
func ScrubAIPhrases(md string) string {
	md = cnFillerRe.ReplaceAllString(md, "")
	capNext := func(m string, re *regexp.Regexp) string {
		sub := re.FindStringSubmatch(m)
		return strings.ToUpper(sub[len(sub)-1])
	}
	md = enOpenerRe.ReplaceAllStringFunc(md, func(m string) string { return capNext(m, enOpenerRe) })
	md = enNoteRe.ReplaceAllStringFunc(md, func(m string) string { return capNext(m, enNoteRe) })
	md = delveRe.ReplaceAllStringFunc(md, func(m string) string {
		out := delveForms[strings.ToLower(delveRe.FindStringSubmatch(m)[1])]
		return matchCase(m, out)
	})
	md = tapestryRe.ReplaceAllStringFunc(md, func(m string) string {
		out := "mix of"
		if strings.HasPrefix(strings.ToLower(m), "a ") {
			out = "a mix of"
		}
		return matchCase(m, out)
	})
	return md
}

// matchCase capitalises repl when the original started with an upper-case letter.
func matchCase(orig, repl string) string {
	r, _ := utf8.DecodeRuneInString(orig)
	if unicode.IsUpper(r) {
		return strings.ToUpper(repl[:1]) + repl[1:]
	}
	return repl
}

// DropPiracyLines removes lines that point readers at pirated sources
// (net-disk links, free full downloads, modded APKs, ...). It returns the
// cleaned markdown and how many lines were removed.
func DropPiracyLines(md string) (string, int) {
	lines := strings.Split(md, "\n")
	out := lines[:0]
	removed := 0
	for _, l := range lines {
		if piracyRe.MatchString(l) {
			removed++
			continue
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n"), removed
}

// HasPiracyHint reports whether a text contains a piracy pointer.
func HasPiracyHint(s string) bool { return piracyRe.MatchString(s) }
