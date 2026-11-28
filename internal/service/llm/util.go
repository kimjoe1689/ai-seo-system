package llm

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer/html"
)

var md = goldmark.New(
	goldmark.WithExtensions(extension.Table, extension.Strikethrough, extension.Linkify),
	goldmark.WithParserOptions(parser.WithAutoHeadingID()),
	// Raw HTML from the model is NOT passed through (no html.WithUnsafe()).
	goldmark.WithRendererOptions(html.WithHardWraps()),
)

// RenderMarkdown converts article markdown into safe HTML.
func RenderMarkdown(src string) (string, error) {
	var buf bytes.Buffer
	if err := md.Convert([]byte(src), &buf); err != nil {
		return "", err
	}
	return buf.String(), nil
}

var (
	fenceRe   = regexp.MustCompile("(?s)^\\s*```[a-zA-Z]*\\s*\n(.*?)\n?```\\s*$")
	slugBadRe = regexp.MustCompile(`[^a-z0-9]+`)
)

// ExtractJSON finds the first JSON object/array in an LLM reply (tolerating
// code fences and chatter around it) and decodes it into v.
func ExtractJSON(s string, v any) error {
	s = strings.TrimSpace(s)
	if m := fenceRe.FindStringSubmatch(s); m != nil {
		s = strings.TrimSpace(m[1])
	}
	start := strings.IndexAny(s, "{[")
	if start < 0 {
		return errors.New("llm: no JSON found in reply")
	}
	closer := byte('}')
	if s[start] == '[' {
		closer = ']'
	}
	end := strings.LastIndexByte(s, closer)
	if end <= start {
		return errors.New("llm: unterminated JSON in reply")
	}
	if err := json.Unmarshal([]byte(s[start:end+1]), v); err != nil {
		return errors.New("llm: invalid JSON in reply: " + err.Error())
	}
	return nil
}

// CleanMarkdown strips an enclosing code fence and a leading H1 (the title is
// rendered separately by the theme template).
func CleanMarkdown(s string) string {
	s = strings.TrimSpace(s)
	if low := strings.ToLower(s); strings.HasPrefix(low, "```markdown") || strings.HasPrefix(low, "```md") {
		if m := fenceRe.FindStringSubmatch(s); m != nil {
			s = strings.TrimSpace(m[1])
		}
	}
	lines := strings.Split(s, "\n")
	for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}
	if len(lines) > 0 && strings.HasPrefix(lines[0], "# ") {
		lines = lines[1:]
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// Slugify makes an ASCII URL slug; returns "" when nothing usable remains
// (e.g. pure CJK input) so callers can fall back to something else.
func Slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = slugBadRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if len(s) > 80 {
		s = strings.Trim(s[:80], "-")
	}
	return s
}

// NormalizeTags lower-noise tags for the comma separated storage format.
func NormalizeTags(tags []string, max int) string {
	seen := map[string]bool{}
	var out []string
	for _, t := range tags {
		t = strings.TrimSpace(strings.NewReplacer(",", " ", "，", " ", "%", "", "_", " ").Replace(t))
		if t == "" || seen[strings.ToLower(t)] {
			continue
		}
		seen[strings.ToLower(t)] = true
		out = append(out, t)
		if len(out) >= max {
			break
		}
	}
	return strings.Join(out, ",")
}
