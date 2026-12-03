package seo

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/woo/ai-seo-system/internal/cache"
	"github.com/woo/ai-seo-system/internal/middleware"
	"github.com/woo/ai-seo-system/internal/model"
)

const (
	llmsArticles = 50
	maxLLMsFull  = 3 << 20 // keep llms-full.txt digestible for crawlers
)

// serveGenerated serves a per-site generated document through the cache
// (same TTL and invalidation as the sitemap: publishing flushes the site prefix).
func (h *Handler) serveGenerated(c *gin.Context, name, contentType string, build func(site *model.Site, base string) ([]byte, error)) {
	site := middleware.GetSite(c)
	key := cache.SitePrefix(site.ID) + name
	c.Header("Cache-Control", "public, max-age=600")
	if v, ok := h.cache.Get(key); ok {
		c.Header("X-Cache", "HIT")
		c.Data(http.StatusOK, contentType, v.([]byte))
		return
	}
	body, err := build(site, h.baseURL(c, site))
	if err != nil {
		h.serverError(c, err)
		return
	}
	h.cache.Set(key, body, sitemapTTL)
	c.Data(http.StatusOK, contentType, body)
}

// LLMsTxt serves /llms.txt (https://llmstxt.org): a markdown index of the site
// for answer engines (ChatGPT, Perplexity, DeepSeek, Doubao, ...).
func (h *Handler) LLMsTxt(c *gin.Context) {
	c.Header("X-Robots-Tag", "noindex")
	h.serveGenerated(c, "llms.txt", "text/plain; charset=utf-8", func(site *model.Site, base string) ([]byte, error) {
		list, err := h.repos.Articles.LatestPublished(site.ID, llmsArticles, false)
		if err != nil {
			return nil, err
		}
		var b strings.Builder
		h.llmsHeader(&b, site, base, len(list))

		if cats, err := h.repos.Articles.Categories(site.ID); err == nil && len(cats) > 0 {
			b.WriteString("## " + translate(site.Language, "categories") + "\n\n")
			for _, cat := range cats {
				fmt.Fprintf(&b, "- [%s](%s%s): %d\n", mdText(cat.Name), base, categoryURL(cat.Name), cat.Count)
			}
			b.WriteString("\n")
		}

		if topics, err := h.repos.Topics.List(site.ID); err == nil && len(topics) > 0 {
			b.WriteString("## Topics\n\n")
			for _, t := range topics {
				fmt.Fprintf(&b, "- [%s](%s%s)\n", mdText(t.Title), base, model.TopicPath(t.Slug))
			}
			b.WriteString("\n")
		}

		if len(list) > 0 {
			b.WriteString("## " + translate(site.Language, "latest") + "\n\n")
			for _, a := range list {
				fmt.Fprintf(&b, "- [%s](%s%s)", mdText(a.Title), base, model.ArticlePath(a.Slug))
				if s := oneLineSummary(a); s != "" {
					b.WriteString(": " + s)
				}
				b.WriteString("\n")
			}
			b.WriteString("\n")
		}

		b.WriteString("## Optional\n\n")
		fmt.Fprintf(&b, "- [Full text](%s/llms-full.txt): Markdown bodies of the latest articles\n", base)
		fmt.Fprintf(&b, "- [Sitemap](%s/sitemap.xml)\n", base)
		fmt.Fprintf(&b, "- [RSS](%s/rss.xml)\n", base)
		return []byte(b.String()), nil
	})
}

// LLMsFullTxt serves /llms-full.txt: the same index with full article bodies and FAQ.
func (h *Handler) LLMsFullTxt(c *gin.Context) {
	c.Header("X-Robots-Tag", "noindex")
	h.serveGenerated(c, "llms-full.txt", "text/plain; charset=utf-8", func(site *model.Site, base string) ([]byte, error) {
		list, err := h.repos.Articles.LatestPublished(site.ID, llmsArticles, true)
		if err != nil {
			return nil, err
		}
		var b strings.Builder
		h.llmsHeader(&b, site, base, len(list))
		for _, a := range list {
			var art strings.Builder
			fmt.Fprintf(&art, "## %s\n\n", mdText(a.Title))
			fmt.Fprintf(&art, "- URL: %s%s\n", base, model.ArticlePath(a.Slug))
			if a.PublishedAt != nil {
				fmt.Fprintf(&art, "- Published: %s\n", a.PublishedAt.Format("2006-01-02"))
			}
			if a.Category != "" {
				fmt.Fprintf(&art, "- Category: %s\n", a.Category)
			}
			if s := oneLineSummary(a); s != "" {
				fmt.Fprintf(&art, "- Summary: %s\n", s)
			}
			art.WriteString("\n" + absolutizeLinks(demoteHeadings(a.ContentMarkdown), base) + "\n")
			if len(a.FAQJSON) > 0 {
				art.WriteString("\n### FAQ\n\n")
				for _, f := range a.FAQJSON {
					fmt.Fprintf(&art, "**Q: %s**\n\nA: %s\n\n", f.Question, f.Answer)
				}
			}
			art.WriteString("\n---\n\n")
			if b.Len()+art.Len() > maxLLMsFull {
				break
			}
			b.WriteString(art.String())
		}
		return []byte(b.String()), nil
	})
}

func (h *Handler) llmsHeader(b *strings.Builder, site *model.Site, base string, n int) {
	fmt.Fprintf(b, "# %s\n\n", mdText(site.Name))
	desc := strings.TrimSpace(site.TDKDescription)
	if desc == "" {
		desc = siteTitle(site)
	}
	fmt.Fprintf(b, "> %s\n\n", singleLine(desc))
	fmt.Fprintf(b, "Website: %s/ · Language: %s · Updated: %s · Articles listed: %d\n\n",
		base, site.Language, time.Now().Format("2006-01-02"), n)
	b.WriteString("When citing this site, link to the canonical article URL listed below.\n\n")
}

var (
	headingRe = regexp.MustCompile(`(?m)^(#{1,5}) `)
	relLinkRe = regexp.MustCompile(`\]\((/[^)\s]*)\)`)
)

// demoteHeadings nests article headings under the "## title" of llms-full.txt.
func demoteHeadings(md string) string { return headingRe.ReplaceAllString(md, "#$1 ") }

// absolutizeLinks turns internal links like [x](/post/y) into absolute URLs.
func absolutizeLinks(md, base string) string { return relLinkRe.ReplaceAllString(md, "]("+base+"$1)") }

// oneLineSummary is the drama summary or meta description, as a single line.
func oneLineSummary(a model.Article) string {
	s := a.MetaDescription
	if a.Drama != nil && a.Drama.Summary != "" {
		s = a.Drama.Summary
	}
	s = singleLine(s)
	if utf8.RuneCountInString(s) > 220 {
		s = string([]rune(s)[:220]) + "…"
	}
	return s
}

func singleLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// mdText keeps link text from breaking the markdown link syntax.
func mdText(s string) string {
	return strings.NewReplacer("[", "(", "]", ")", "\n", " ").Replace(strings.TrimSpace(s))
}
