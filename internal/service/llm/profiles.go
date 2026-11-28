package llm

import (
	"strings"

	"github.com/woo/ai-seo-system/internal/model"
)

// Prompt profile ids (stored in sites.prompt_profile).
const (
	ProfileDefault             = "default"
	ProfileCNDramaGuide        = "cn_drama_guide"
	ProfileCNDramaListicle     = "cn_drama_listicle"
	ProfileGlobalDramaWatch    = "global_drama_watch"
	ProfileGlobalDramaListicle = "global_drama_listicle"
)

// Profile bundles the niche-specific rules injected into each pipeline step.
type Profile struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Market      string `json:"market"`               // cn | global | "" (any)
	DramaKind   string `json:"drama_kind,omitempty"` // series | list | "" (generic article)

	maxFAQ  int
	outline string // required structure for the outline step
	body    string // writing rules for the body step
	faq     string // FAQ guidance for the meta step
	expand  string // niche hint for keyword expansion
}

func (p Profile) IsDrama() bool { return p.DramaKind != "" }

var profileOrder = []string{
	ProfileDefault, ProfileCNDramaGuide, ProfileCNDramaListicle, ProfileGlobalDramaWatch, ProfileGlobalDramaListicle,
}

var profiles = map[string]Profile{
	ProfileDefault: {
		ID: ProfileDefault, Label: "通用 SEO 文章", Description: "Generic informational / commercial articles for any niche.",
		maxFAQ: 5,
		body: `- Start with a 2-3 sentence introduction (no heading) that includes the primary keyword within the first 100 words and states what the reader will learn.
- Use short paragraphs, bullet/numbered lists and, where useful, one Markdown table.
- Weave in semantically related terms naturally; avoid keyword stuffing (primary keyword density under 2%).
- Be specific and practical: concrete examples, steps, numbers only when you are certain they are accurate.
- End with a brief conclusion section (## heading) with a clear takeaway.`,
		faq: `3-5 FAQ items that real searchers ask about this topic (People-Also-Ask style). Each "answer" is 40-80 words (CJK: 60-150 characters), plain text, directly answers the question, consistent with the article.`,
	},

	ProfileCNDramaGuide: {
		ID: ProfileCNDramaGuide, Label: "境内短剧 · 剧情/剧评/看点", Market: model.MarketCN, DramaKind: model.DramaKindSeries,
		Description: "单部短剧深度解析:剧情梗概、看点爽点、角色演员、结局解析、适合人群。适配百度 / 必应中文。",
		maxFAQ:      4,
		outline: `这是一篇“单部短剧深度解析”文章，面向百度 / 必应中文搜索。H2 用自然口语化的中文写，并带上剧名，必须覆盖以下搜索意图（按此顺序）：
1. 剧集基础档案（题材 / 集数 / 核心标签 / 看点指数）
2. 剧情梗概（无剧透）
3. 核心看点与爽点拆解
4. 主要角色与演员看点
5. 结局解析（含剧透）
6. 适合人群与观看建议
可按关键词再补充 1 个相关 H2（例如“在哪里可以看正版”）。`,
		body: `- 正文第一段（不加标题）控制在 120 字以内，直接回答关键词的核心问题：剧名、题材、一句话看点，方便百度精选摘要抓取。
- “剧集基础档案”一节必须是 Markdown 表格（渲染为 HTML 表格），至少包含 题材 / 集数 / 核心标签 / 看点指数（★1-5）四行；不确定的信息写“以官方平台为准”，绝不编造。
- “结局解析”一节的第一行必须是引用块：> ⚠️ 剧透预警：以下内容涉及大结局，未看完请谨慎阅读。
- H2 / H3 层次清晰；每段 2-4 句，多写具体情节和名场面，少写空泛评价。
- 口语化、有观点，像资深短剧博主写给朋友的推荐，不要播音腔和公文腔。
- 合规：不使用“最好看”“第一”“国家级”“绝对”“史上最”等广告法极限词；不出现盗版、网盘、免费下载、资源分享、破解 VIP 等任何引导；观看渠道只写“官方授权平台 / 正版 App”。`,
		faq:    `恰好 4 个中文高频长尾问答，问题要像用户在百度搜索框里输入的样子，例如“《剧名》大结局是什么？”“《剧名》在哪里可以看正版？”“《剧名》一共多少集？”“《剧名》男主是谁演的？”。每个回答 60-150 字，直接回答；不确定的信息给出查询建议，不编造平台独家信息，不出现盗版引导。`,
		expand: `Niche: Chinese short dramas (国产短剧/微短剧). Produce queries real users type into Baidu, e.g. 《剧名》大结局 / 全集剧情 / 演员表 / 在哪看 / 第X集讲了什么, 类型+短剧推荐, 类似《XX》的短剧.`,
	},

	ProfileCNDramaListicle: {
		ID: ProfileCNDramaListicle, Label: "境内短剧 · 盘点/合集/推荐", Market: model.MarketCN, DramaKind: model.DramaKindList,
		Description: "“2026 必看甜宠/逆袭/战神短剧推荐”“类似《XX》的短剧”等泛流量盘点词。",
		maxFAQ:      5,
		outline: `这是一篇“短剧盘点 / 合集推荐”文章（如“2026 必看甜宠短剧推荐”“类似《XX》的短剧”）。大纲结构：
1. 第一个 H2：快速推荐榜单
2. 每部剧一个独立 H2（5-10 部），格式“序号. 《剧名》：一句话卖点”，每个 H2 下有 3 个 H3：核心设定 / 推荐理由 / 名场面亮点
3. 最后一个 H2：选剧建议`,
		body: `- 正文第一段（不加标题）控制在 120 字以内，说明这份榜单的筛选标准和适合谁看。
- “快速推荐榜单”必须是 Markdown 表格，列为：剧名 / 题材 / 集数 / 推荐指数（★）/ 一句话看点。
- 每部剧独立 H2，下含 核心设定 / 推荐理由 / 名场面亮点 三个 H3；只写真实存在、你有把握的短剧，集数、演员等拿不准的写“以平台为准”。
- 最后“选剧建议”按口味、时长、心情给出具体建议。
- 口语化、有态度，避免每部剧都用同样的夸奖句式。
- 合规：不使用广告法极限词（最、第一、国家级、绝对等）；不出现盗版、网盘、免费下载、资源分享等任何引导；观看渠道只写“官方授权平台 / 正版 App”。`,
		faq:    `3-5 个中文高频长尾问答（如“有哪些类似《XX》的短剧？”“甜宠短剧在哪里看正版？”），每个回答 60-150 字，直接回答，不出现盗版引导。`,
		expand: `Niche: Chinese short-drama roundups. Produce queries like 2026+题材+短剧推荐, 类似《XX》的短剧, 短剧排行榜, 甜宠/逆袭/战神/古装/重生 短剧合集, 好看的短剧有哪些.`,
	},

	ProfileGlobalDramaWatch: {
		ID: ProfileGlobalDramaWatch, Label: "境外短剧 · Where to Watch / Cast / Ending", Market: model.MarketGlobal, DramaKind: model.DramaKindSeries,
		Description: "Single-title pages: Quick Verdict, synopsis, where to watch, cast, ending explained. Google E-E-A-T + Featured Snippets.",
		maxFAQ:      5,
		outline: `This is a single-title vertical drama page for Google (English / multilingual), built for E-E-A-T and Featured Snippets.
Use exactly these H2 sections in this order (add the drama title naturally where it reads well):
1. Quick Verdict
2. Plot Synopsis (No Spoilers)
3. Where to Watch & Episode Guide
4. Cast & Characters
5. Ending Explained
6. Similar Vertical Dramas to Watch Next`,
		body: `- Do not write an introduction before the first heading; open directly with "## Quick Verdict" followed by a blockquote box: "> **Quick Verdict:** ..." of at most 50 words that gives the core takeaway (who it is for, tone, whether it is worth binging).
- Plot Synopsis: spoiler-free, 2-3 short paragraphs.
- Where to Watch & Episode Guide: a Markdown table with columns Platform | Episodes | Release Pacing | How to Watch (free episodes, coins, subscription). Only list official apps and platforms; if you are unsure write "Check the app for availability". Follow it with a short pacing note (episode length, where the big cliffhangers land).
- Cast & Characters: bullet list of characters with a one-line description each; only name actors you are certain about.
- Ending Explained: the first line must be "> ⚠️ **Spoiler Alert:** this section reveals the ending." then explain the finale and what it means.
- Similar Vertical Dramas to Watch Next: 3-5 real titles with one line on the shared trope.
- Write like an experienced reviewer who has watched it (E-E-A-T): concrete scene-level observations, honest caveats, no invented ratings, stats or quotes.
- Natural, idiomatic English for North American / Southeast Asian short-drama fans; use terms like vertical drama, mini-series, binge-worthy, cliffhanger and trope where they fit, never stuffed.
- Never mention piracy, free-download sites, modded APKs, Telegram or other unofficial sources.`,
		faq:    `4-5 People-Also-Ask questions, e.g. "Where can I watch <title> legally?", "How many episodes does <title> have?", "Does <title> have a happy ending?", "Is <title> based on a novel?". Each "answer" is 40-80 words, plain text, factual and hedged when unsure; never point to unofficial sources.`,
		expand: `Niche: English-language vertical / short dramas (ReelShort, DramaBox, ShortMax, GoodShort...). Produce queries like "<title> full episodes", "<title> ending explained", "<title> cast", "where to watch <title>", "<trope> short drama".`,
	},

	ProfileGlobalDramaListicle: {
		ID: ProfileGlobalDramaListicle, Label: "境外短剧 · Top 榜单 / App 对比", Market: model.MarketGlobal, DramaKind: model.DramaKindList,
		Description: `"Best Vertical Dramas on [Platform]", "Apps Like ReelShort/DramaBox", "Top CEO/Werewolf/Revenge Short Dramas".`,
		maxFAQ:      5,
		outline: `This is a ranking / app comparison article (e.g. "Best Vertical Dramas on ReelShort", "Apps Like ReelShort and DramaBox", "Top CEO / Werewolf / Revenge Short Dramas"). Structure:
1. First H2: Quick Comparison
2. One H2 per pick (6-10 picks) formatted "N. <Title>: <one-line hook>", each with H3s "The Premise", "Why It's Binge-Worthy", "Best Moment" (for app comparisons use "Library & Genres", "Pricing & Coins", "Pros and Cons")
3. Last H2: How to Pick Your Next Binge (viewing guide)`,
		body: `- Open with at most 2 sentences (no heading) that state the selection criteria and who the list is for.
- "Quick Comparison" must be a Markdown table with columns Title | Trope | Where to Watch | Rating, where Rating is clearly labelled as our editorial score out of 5.
- Give every pick its own H2 with the H3s from the outline; only include real titles / apps you are confident exist, and hedge details you are unsure about ("episode count varies by region").
- The viewing guide covers free episodes vs coins vs subscriptions, watching on desktop vs phone and how to avoid paying twice; official apps only.
- Natural, idiomatic English; use vertical drama, mini-series, binge-worthy, cliffhanger and trope where they fit; vary the praise for each pick.
- Never mention piracy, free-download sites, modded APKs, Telegram or other unofficial sources.`,
		faq:    `3-5 People-Also-Ask questions about the list topic (e.g. "What apps are like ReelShort?", "Which short drama app is free?"). Each "answer" is 40-80 words, plain text, official sources only.`,
		expand: `Niche: vertical / short drama rankings and app comparisons. Produce queries like "best vertical dramas on <app>", "apps like ReelShort", "best <trope> short dramas", "short drama apps free".`,
	},
}

// GetProfile returns the profile for an id; unknown ids fall back to default.
func GetProfile(id string) Profile {
	if p, ok := profiles[strings.TrimSpace(id)]; ok {
		return p
	}
	return profiles[ProfileDefault]
}

// IsProfile reports whether id names a known profile.
func IsProfile(id string) bool {
	_, ok := profiles[id]
	return ok
}

// Profiles lists every profile in display order.
func Profiles() []Profile {
	out := make([]Profile, 0, len(profileOrder))
	for _, id := range profileOrder {
		out = append(out, profiles[id])
	}
	return out
}

// bannedPhrases are high-frequency "AI tone" clichés the model must avoid.
var bannedPhrases = []string{
	"总而言之", "综上所述", "不可否认", "毋庸置疑", "值得一提的是", "在当今快节奏的社会", "随着科技的不断发展", "让我们一起来看看",
	"In today's fast-paced world", "In conclusion", "delve into", "tapestry", "navigate the complexities",
	"it's important to note", "in the ever-evolving", "unlock the power", "game-changer", "Let's dive in",
}

const styleRules = `Style rules (sound like a human expert, not an AI):
- Never use these clichés or close variants: %s.
- Vary sentence length, prefer concrete details over generic praise, and never end sections with empty summaries.`

func marketHint(market string) string {
	if market == model.MarketCN {
		return "Target market: mainland China. Optimise for Baidu and Bing China search habits (Chinese query phrasing, featured-snippet friendly first paragraph)."
	}
	return "Target market: global. Optimise for Google and Bing (People-Also-Ask, Featured Snippets, E-E-A-T)."
}
