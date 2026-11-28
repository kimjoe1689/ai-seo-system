package llm

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/woo/ai-seo-system/internal/model"
)

// Generator runs the multi-step SEO content workflow on top of a Client.
type Generator struct {
	Client *Client
}

type Section struct {
	H2 string   `json:"h2"`
	H3 []string `json:"h3"`
}

type Outline struct {
	Title    string    `json:"title"`
	Slug     string    `json:"slug"`
	Tags     []string  `json:"tags"`
	Sections []Section `json:"sections"`
}

// Text renders the outline as markdown headings for the body prompt.
func (o Outline) Text() string {
	var b strings.Builder
	for _, s := range o.Sections {
		b.WriteString("## " + strings.TrimSpace(s.H2) + "\n")
		for _, h := range s.H3 {
			b.WriteString("### " + strings.TrimSpace(h) + "\n")
		}
	}
	return b.String()
}

type ArticleInput struct {
	Keyword  string
	Intent   string
	Language string
	SiteName string
	// Profile is the prompt profile id (see Profiles); Market is cn | global.
	Profile string
	Market  string
	// Internal link candidates: published articles of the same site.
	Links []LinkTarget
	// MaxInternalLinks caps automatic internal links (default 5).
	MaxInternalLinks int
}

type ArticleOutput struct {
	Title           string
	Slug            string // may be empty when the model returned no usable ASCII slug
	MetaDescription string
	Markdown        string
	HTML            string
	FAQs            []model.FAQ
	Tags            string
	InternalLinks   int
	Profile         string
	Drama           *model.DramaMeta // nil unless the profile is a drama profile
}

// GenerateArticle runs: outline -> body -> meta description + FAQ (+ drama
// facts) -> internal links -> markdown to HTML.
func (g *Generator) GenerateArticle(ctx context.Context, in ArticleInput) (*ArticleOutput, error) {
	prof := GetProfile(in.Profile)
	system := systemPrompt(prof, in.Market)

	// 1. Outline
	raw, err := g.Client.Ask(ctx, system, promptOutline(prof, in.Keyword, in.Intent, in.Language, in.SiteName))
	if err != nil {
		return nil, fmt.Errorf("outline: %w", err)
	}
	var outline Outline
	if err := ExtractJSON(raw, &outline); err != nil {
		return nil, fmt.Errorf("outline: %w", err)
	}
	outline.Title = strings.TrimSpace(outline.Title)
	if outline.Title == "" || len(outline.Sections) == 0 {
		return nil, fmt.Errorf("outline: model returned an empty plan")
	}

	// 2. Body
	body, err := g.Client.Ask(ctx, system, promptBody(prof, in.Keyword, in.Intent, in.Language, outline.Title, outline.Text()))
	if err != nil {
		return nil, fmt.Errorf("body: %w", err)
	}
	markdown := ScrubAIPhrases(CleanMarkdown(body))
	if prof.IsDrama() {
		markdown, _ = DropPiracyLines(markdown)
	}
	if utf8.RuneCountInString(markdown) < 200 {
		return nil, fmt.Errorf("body: generated content too short")
	}

	// 3. Meta description + FAQ (+ structured drama facts)
	meta := struct {
		MetaDescription string           `json:"meta_description"`
		FAQs            []model.FAQ      `json:"faqs"`
		Drama           *model.DramaMeta `json:"drama"`
	}{}
	excerpt := truncateRunes(markdown, 3500)
	if raw, err := g.Client.Ask(ctx, system, promptMetaFAQ(prof, in.Keyword, outline.Title, in.Language, excerpt)); err != nil {
		return nil, fmt.Errorf("meta/faq: %w", err)
	} else if err := ExtractJSON(raw, &meta); err != nil {
		return nil, fmt.Errorf("meta/faq: %w", err)
	}
	faqs := make([]model.FAQ, 0, prof.maxFAQ)
	for _, f := range meta.FAQs {
		q, a := strings.TrimSpace(f.Question), strings.TrimSpace(ScrubAIPhrases(f.Answer))
		if q == "" || a == "" || len(faqs) >= prof.maxFAQ || (prof.IsDrama() && HasPiracyHint(q+a)) {
			continue
		}
		faqs = append(faqs, model.FAQ{Question: q, Answer: a})
	}
	desc := strings.TrimSpace(meta.MetaDescription)
	if desc == "" {
		desc = truncateRunes(plainExcerpt(markdown), 155)
	}

	// 4. Internal links (deterministic post-processing, not left to the model)
	maxLinks := in.MaxInternalLinks
	if maxLinks <= 0 {
		maxLinks = 5
	}
	linked, n := InsertInternalLinks(markdown, in.Links, maxLinks)

	html, err := RenderMarkdown(linked)
	if err != nil {
		return nil, fmt.Errorf("render: %w", err)
	}

	return &ArticleOutput{
		Title:           outline.Title,
		Slug:            Slugify(outline.Slug),
		MetaDescription: truncateRunes(desc, 300),
		Markdown:        linked,
		HTML:            html,
		FAQs:            faqs,
		Tags:            NormalizeTags(outline.Tags, 5),
		InternalLinks:   n,
		Profile:         prof.ID,
		Drama:           normalizeDrama(prof, meta.Drama),
	}, nil
}

// normalizeDrama trims the model's drama facts and drops empty values.
func normalizeDrama(p Profile, d *model.DramaMeta) *model.DramaMeta {
	if !p.IsDrama() || d == nil {
		return nil
	}
	clean := func(in []string, max int) []string {
		var out []string
		seen := map[string]bool{}
		for _, s := range in {
			s = strings.TrimSpace(s)
			if s == "" || seen[strings.ToLower(s)] || HasPiracyHint(s) {
				continue
			}
			seen[strings.ToLower(s)] = true
			out = append(out, truncateRunes(s, 80))
			if len(out) >= max {
				break
			}
		}
		return out
	}
	out := &model.DramaMeta{
		Kind:          p.DramaKind,
		Title:         truncateRunes(strings.TrimSpace(d.Title), 120),
		AlternateName: truncateRunes(strings.TrimSpace(d.AlternateName), 120),
		Genres:        clean(d.Genres, 4),
		Cast:          clean(d.Cast, 8),
		Platforms:     clean(d.Platforms, 5),
		Tropes:        clean(d.Tropes, 6),
		Summary:       truncateRunes(strings.TrimSpace(ScrubAIPhrases(d.Summary)), 200),
	}
	if d.Episodes > 0 && d.Episodes < 1000 {
		out.Episodes = d.Episodes
	}
	if p.DramaKind == model.DramaKindList {
		out.Title, out.AlternateName, out.Episodes, out.Cast = "", "", 0, nil
		for _, it := range d.Items {
			t := strings.TrimSpace(it.Title)
			if t == "" || len(out.Items) >= 20 {
				continue
			}
			out.Items = append(out.Items, model.DramaItem{
				Title:    truncateRunes(t, 120),
				Genre:    truncateRunes(strings.TrimSpace(it.Genre), 60),
				Platform: truncateRunes(strings.TrimSpace(it.Platform), 60),
			})
		}
		if len(out.Items) == 0 {
			return nil
		}
	} else if out.Title == "" {
		return nil
	}
	return out
}

type ExpandedKeyword struct {
	Keyword string `json:"keyword"`
	Intent  string `json:"intent"`
	Cluster string `json:"cluster"`
}

// ExpandKeywords uses the model to fission a seed keyword into long-tail queries.
func (g *Generator) ExpandKeywords(ctx context.Context, seed, language string, count int, intent, profile string) ([]ExpandedKeyword, error) {
	if count <= 0 || count > 100 {
		count = 30
	}
	raw, err := g.Client.Ask(ctx, systemSEO, promptExpandKeywords(GetProfile(profile), seed, language, count, intent))
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Keywords []ExpandedKeyword `json:"keywords"`
	}
	if err := ExtractJSON(raw, &parsed); err != nil {
		// Some models return a bare array.
		var arr []ExpandedKeyword
		if err2 := ExtractJSON(raw, &arr); err2 != nil {
			return nil, err
		}
		parsed.Keywords = arr
	}
	seen := map[string]bool{}
	out := make([]ExpandedKeyword, 0, len(parsed.Keywords))
	for _, k := range parsed.Keywords {
		k.Keyword = strings.TrimSpace(k.Keyword)
		key := strings.ToLower(k.Keyword)
		if k.Keyword == "" || seen[key] {
			continue
		}
		seen[key] = true
		if k.Intent != model.IntentCommercial {
			k.Intent = model.IntentInformational
		}
		k.Cluster = strings.TrimSpace(k.Cluster)
		out = append(out, k)
	}
	return out, nil
}

// Ping verifies the endpoint / key / model with a tiny request.
func (g *Generator) Ping(ctx context.Context) (string, error) {
	return g.Client.Chat(ctx, []Message{{Role: "user", Content: "Reply with the single word: pong"}})
}

func truncateRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:n]))
}

// plainExcerpt strips markdown syntax roughly, for the meta description fallback.
func plainExcerpt(md string) string {
	var parts []string
	for _, l := range strings.Split(md, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") || strings.HasPrefix(l, "|") || strings.HasPrefix(l, "```") {
			continue
		}
		l = strings.NewReplacer("**", "", "*", "", "`", "").Replace(l)
		parts = append(parts, l)
		if len(parts) >= 2 {
			break
		}
	}
	return strings.Join(parts, " ")
}
