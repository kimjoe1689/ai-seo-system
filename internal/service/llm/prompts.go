package llm

import (
	"fmt"
	"strings"

	"github.com/woo/ai-seo-system/internal/model"
)

// languageName maps site language codes to a prompt-friendly language name.
func languageName(code string) string {
	c := strings.ToLower(strings.TrimSpace(code))
	switch {
	case strings.HasPrefix(c, "zh-tw"), strings.HasPrefix(c, "zh-hk"), strings.HasPrefix(c, "zh-hant"):
		return "Traditional Chinese (繁體中文)"
	case strings.HasPrefix(c, "zh"):
		return "Simplified Chinese (简体中文)"
	case strings.HasPrefix(c, "en"), c == "":
		return "English"
	case strings.HasPrefix(c, "ja"):
		return "Japanese (日本語)"
	case strings.HasPrefix(c, "ko"):
		return "Korean (한국어)"
	case strings.HasPrefix(c, "es"):
		return "Spanish (Español)"
	case strings.HasPrefix(c, "fr"):
		return "French (Français)"
	case strings.HasPrefix(c, "de"):
		return "German (Deutsch)"
	case strings.HasPrefix(c, "pt"):
		return "Portuguese (Português)"
	case strings.HasPrefix(c, "ru"):
		return "Russian (Русский)"
	case strings.HasPrefix(c, "id"):
		return "Indonesian (Bahasa Indonesia)"
	case strings.HasPrefix(c, "vi"):
		return "Vietnamese (Tiếng Việt)"
	case strings.HasPrefix(c, "th"):
		return "Thai (ไทย)"
	default:
		return "the language with BCP-47 code " + code
	}
}

func isCJK(code string) bool {
	c := strings.ToLower(code)
	return strings.HasPrefix(c, "zh") || strings.HasPrefix(c, "ja") || strings.HasPrefix(c, "ko")
}

const systemSEO = `You are a senior SEO content strategist and subject-matter writer.
You write helpful, accurate, people-first content that satisfies search intent and follows Google's E-E-A-T guidelines.
Never invent statistics, quotes, studies or brand claims. Never mention that you are an AI.
When asked for JSON, reply with ONLY valid JSON - no markdown fences, no commentary.`

// systemPrompt is the shared system message plus the market and anti-AI-tone rules.
func systemPrompt(p Profile, market string) string {
	var b strings.Builder
	b.WriteString(systemSEO)
	if p.IsDrama() {
		b.WriteString("\nYou specialise in short dramas (vertical dramas / 微短剧): plots, tropes, casts, platforms and audience taste.")
	}
	b.WriteString("\n" + marketHint(market))
	b.WriteString("\n" + fmt.Sprintf(styleRules, `"`+strings.Join(bannedPhrases, `", "`)+`"`))
	return b.String()
}

func intentHint(intent string) string {
	if strings.EqualFold(intent, "commercial") {
		return "The search intent is COMMERCIAL: help the reader compare options and decide - include criteria, pros/cons, who each option suits, a comparison table and a clear recommendation, without sounding spammy."
	}
	return "The search intent is INFORMATIONAL: answer the question thoroughly - definitions, step-by-step explanations, examples, common mistakes and practical tips."
}

// promptExpandKeywords asks for long-tail variations of a seed keyword.
func promptExpandKeywords(p Profile, seed, language string, count int, intent string) string {
	intentLine := "Mix informational and commercial intents."
	if intent == "informational" || intent == "commercial" {
		intentLine = "All keywords should have " + intent + " intent."
	}
	niche := ""
	if p.expand != "" {
		niche = p.expand + "\n"
	}
	return fmt.Sprintf(`Seed keyword: "%s"
Target language: %s
Generate %d distinct, realistic long-tail search queries related to the seed keyword that real users type into search engines.
%s
%sGroup them into 3-8 topical clusters (short cluster names in the target language).
Avoid duplicates and near-duplicates. Do not number them.

Reply with ONLY this JSON shape:
{"keywords":[{"keyword":"...","intent":"informational|commercial","cluster":"..."}]}`,
		seed, languageName(language), count, intentLine, niche)
}

// promptOutline asks for the SEO title, slug and the H2/H3 outline.
func promptOutline(p Profile, keyword, intent, language, siteName string) string {
	structure := `- "sections": 5-8 H2 sections in logical order; each with 0-4 H3 subheadings. Do not include a FAQ or conclusion-only filler section titled "Introduction"; the intro is written without a heading.`
	if p.outline != "" {
		structure = `- "sections": the H2 sections (with optional H3 subheadings) following this required structure. Do not add a FAQ section.
` + p.outline
	}
	return fmt.Sprintf(`Primary keyword: "%s"
Website: %s
Target language: %s
%s

Create an SEO article plan:
- "title": the H1. Under 60 characters (Latin) / 30 characters (CJK), contains the primary keyword naturally, compelling, no clickbait.
- "slug": lowercase English words separated by hyphens, 3-7 words, no stop-word stuffing (ASCII only, even if the article is not English).
- "tags": 3-5 short topical tags in the target language.
%s

Reply with ONLY this JSON shape:
{"title":"...","slug":"...","tags":["..."],"sections":[{"h2":"...","h3":["..."]}]}`,
		keyword, siteName, languageName(language), intentHint(intent), structure)
}

// promptBody asks for the full markdown article following the outline.
func promptBody(p Profile, keyword, intent, language, title string, outlineText string) string {
	length := "1500-2200 words"
	if isCJK(language) {
		length = "3000-4500 characters"
	}
	if p.DramaKind == model.DramaKindSeries {
		length = "1200-1800 words"
		if isCJK(language) {
			length = "2500-3500 characters"
		}
	}
	return fmt.Sprintf(`Write the complete article.

Title (H1, do NOT repeat it in the body): %s
Primary keyword: "%s"
Target language: %s
%s
Length: %s.

Follow this outline exactly (## for H2, ### for H3):
%s

Requirements:
%s
- Do NOT add a FAQ section (it is generated separately). Do NOT include the H1, meta text, links, or any commentary.
- Output pure Markdown only (tables in Markdown syntax, no raw HTML).`,
		title, keyword, languageName(language), intentHint(intent), length, outlineText, p.body)
}

// promptMetaFAQ asks for the meta description, FAQ pairs and (for drama
// profiles) the structured drama facts used by the JSON-LD.
func promptMetaFAQ(p Profile, keyword, title, language, excerpt string) string {
	extra, shape := "", `{"meta_description":"...","faqs":[{"question":"...","answer":"..."}]}`
	switch p.DramaKind {
	case model.DramaKindSeries:
		extra = `- "drama": structured facts about the drama in the article: "title" (official title), "alternate_name" (other known title or ""), "genres" (1-4), "episodes" (number, 0 if unknown), "cast" (lead actor names you are certain about, else []), "platforms" (official apps/platforms only), "tropes" (2-5), "summary" (one-sentence verdict, max 160 characters). Never guess - use empty values when unsure.
`
		shape = `{"meta_description":"...","faqs":[{"question":"...","answer":"..."}],"drama":{"title":"...","alternate_name":"","genres":["..."],"episodes":0,"cast":["..."],"platforms":["..."],"tropes":["..."],"summary":"..."}}`
	case model.DramaKindList:
		extra = `- "drama": the ranked titles in article order: "items" (each {"title","genre","platform"}) and "summary" (one sentence describing the list, max 160 characters).
`
		shape = `{"meta_description":"...","faqs":[{"question":"...","answer":"..."}],"drama":{"items":[{"title":"...","genre":"...","platform":"..."}],"summary":"..."}}`
	}
	return fmt.Sprintf(`Article title: %s
Primary keyword: "%s"
Target language: %s

Article excerpt:
"""
%s
"""

Produce:
- "meta_description": 120-155 characters (Latin) / 70-90 characters (CJK), includes the primary keyword, summarises the value, ends with a soft call to action. No quotes.
- "faqs": %s
%s
Reply with ONLY this JSON shape:
%s`,
		title, keyword, languageName(language), excerpt, p.faq, extra, shape)
}
