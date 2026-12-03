package kwclean

import (
	"regexp"
	"strings"
	"unicode"
)

var multiSpace = regexp.MustCompile(`\s+`)

// Default suffix tokens stripped when deriving a cluster root.
var defaultSuffixes = []string{
	"官网入口", "登录入口", "官方入口", "官方网站",
	"官网", "官方", "在线观看", "在线版", "在线", "免费下载", "下载", "入口", "最新", "手机版", "app",
	"official site", "watch online", "free download", "download", "online", "official",
}

// VerticalTag guesses a content vertical from the keyword text.
func VerticalTag(kw string) string {
	l := strings.ToLower(kw)
	switch {
	case containsAny(l, "漫画", "comic", "manga", "二次元", "anime"):
		return "comic"
	case containsAny(l, "短剧", "漫剧", "drama", "reelshort", "电视剧", "网剧"):
		return "drama"
	case containsAny(l, "视频", "短视频", "影视", "电影", "video", "movie", "youtube"):
		return "video"
	case containsAny(l, "新闻", "资讯", "news", "头条"):
		return "news"
	default:
		return ""
	}
}

func containsAny(s string, parts ...string) bool {
	for _, p := range parts {
		if strings.Contains(s, strings.ToLower(p)) {
			return true
		}
	}
	return false
}

// NormalizeKeyword trims, collapses whitespace and normalizes common punctuation.
func NormalizeKeyword(s string) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "\u3000", " ")
	repl := strings.NewReplacer("，", ",", "。", ".", "：", ":", "；", ";", "（", "(", "）", ")", "【", "[", "】", "]", "！", "!", "？", "?")
	s = repl.Replace(s)
	s = multiSpace.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}

// ClusterRoot derives a cluster group from a keyword by stripping noisy suffixes.
func ClusterRoot(kw string) string {
	kw = NormalizeKeyword(kw)
	if kw == "" {
		return ""
	}
	best := kw
	changed := true
	for changed {
		changed = false
		for _, suf := range defaultSuffixes {
			if next := trimSuffixCI(best, suf); next != best {
				next = strings.TrimRight(next, "-_/| ")
				if len([]rune(next)) >= 2 {
					best = next
					changed = true
					break
				}
			}
		}
	}
	if best == "" {
		return truncate(kw, 32)
	}
	return truncate(best, 64)
}

func trimSuffixCI(s, suf string) string {
	rs, rf := []rune(s), []rune(strings.TrimSpace(suf))
	if len(rf) == 0 || len(rs) < len(rf) {
		return s
	}
	tail := string(rs[len(rs)-len(rf):])
	if strings.EqualFold(tail, string(rf)) {
		return string(rs[:len(rs)-len(rf)])
	}
	return s
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// Blocked reports whether the keyword hits any blacklist entry (substring, case-insensitive).
func Blocked(kw string, blacklist []string) bool {
	l := strings.ToLower(NormalizeKeyword(kw))
	if l == "" {
		return false
	}
	for _, b := range blacklist {
		b = strings.ToLower(NormalizeKeyword(b))
		if b == "" {
			continue
		}
		if strings.Contains(l, b) {
			return true
		}
	}
	return false
}

// ParseBlacklist splits a settings value into blacklist tokens (one per line or comma).
func ParseBlacklist(raw string) []string {
	raw = strings.ReplaceAll(raw, ",", "\n")
	raw = strings.ReplaceAll(raw, ";", "\n")
	seen := map[string]bool{}
	var uniq []string
	for _, line := range strings.Split(raw, "\n") {
		v := NormalizeKeyword(line)
		if v == "" {
			continue
		}
		// drop pure whitespace tokens
		if strings.IndexFunc(v, func(r rune) bool { return !unicode.IsSpace(r) }) < 0 {
			continue
		}
		k := strings.ToLower(v)
		if seen[k] {
			continue
		}
		seen[k] = true
		uniq = append(uniq, v)
	}
	return uniq
}

// Enrich fills ClusterGroup / Vertical when empty.
func Enrich(keyword, cluster, vertical string, autoCluster bool) (string, string) {
	keyword = NormalizeKeyword(keyword)
	cluster = strings.TrimSpace(cluster)
	vertical = strings.TrimSpace(vertical)
	if autoCluster && cluster == "" {
		cluster = ClusterRoot(keyword)
	}
	if vertical == "" {
		vertical = VerticalTag(keyword)
	}
	return cluster, vertical
}
