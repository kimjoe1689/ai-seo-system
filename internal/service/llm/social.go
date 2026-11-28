package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/woo/ai-seo-system/internal/model"
)

// LinkPlaceholder marks where automations should put the (tracked) article URL.
const LinkPlaceholder = "{link}"

// SocialInput is the published article the social pack is derived from.
type SocialInput struct {
	Market      string // cn | global
	Language    string
	SiteName    string
	Title       string
	Description string
	Markdown    string
	Tags        string
	Drama       *model.DramaMeta
}

const systemSocialCN = `你是资深的短剧与内容社媒运营，熟悉小红书、抖音/视频号、知乎/百家号的平台调性、推荐机制和社区规范。
你只根据给定文章改写，不编造文章里没有的剧情、演员或数据。要求输出 JSON 时，只输出合法 JSON，不要代码块和解释。`

const systemSocialGlobal = `You are a senior social media manager for short-form drama and entertainment content on TikTok, YouTube Shorts, Reddit, Pinterest and X.
You only repurpose the given article and never invent plot points, cast or numbers it does not contain.
When asked for JSON, reply with ONLY valid JSON - no markdown fences, no commentary.`

func socialSystem(market string) string {
	base := systemSocialGlobal
	if market == model.MarketCN {
		base = systemSocialCN
	}
	return base + "\n" + fmt.Sprintf(styleRules, `"`+strings.Join(bannedPhrases, `", "`)+`"`)
}

func dramaFacts(d *model.DramaMeta) string {
	if d == nil {
		return ""
	}
	var parts []string
	if d.Title != "" {
		parts = append(parts, "title: "+d.Title)
	}
	if len(d.Genres) > 0 {
		parts = append(parts, "genres: "+strings.Join(d.Genres, ", "))
	}
	if d.Episodes > 0 {
		parts = append(parts, "episodes: "+strconv.Itoa(d.Episodes))
	}
	if len(d.Cast) > 0 {
		parts = append(parts, "cast: "+strings.Join(d.Cast, ", "))
	}
	if len(d.Platforms) > 0 {
		parts = append(parts, "platforms: "+strings.Join(d.Platforms, ", "))
	}
	if len(d.Tropes) > 0 {
		parts = append(parts, "tropes: "+strings.Join(d.Tropes, ", "))
	}
	for i, it := range d.Items {
		if i >= 10 {
			break
		}
		parts = append(parts, fmt.Sprintf("pick %d: %s", i+1, it.Title))
	}
	return strings.Join(parts, "; ")
}

func promptSocial(in SocialInput, market string) string {
	var b strings.Builder
	b.WriteString("Create a social media distribution pack for the article below.\n")
	fmt.Fprintf(&b, "Write every text in %s.\n\n", languageName(in.Language))
	fmt.Fprintf(&b, "Site: %s\nArticle title: %s\nArticle summary: %s\n", in.SiteName, in.Title, in.Description)
	if in.Tags != "" {
		fmt.Fprintf(&b, "Article tags: %s\n", in.Tags)
	}
	if f := dramaFacts(in.Drama); f != "" {
		fmt.Fprintf(&b, "Drama facts: %s\n", f)
	}
	fmt.Fprintf(&b, "Article (markdown excerpt):\n\"\"\"\n%s\n\"\"\"\n\n", truncateRunes(in.Markdown, 5000))

	if market == model.MarketCN {
		b.WriteString(`Market: mainland China. Return ONLY JSON with exactly this shape:
{"xiaohongshu":{"title":"...","body":"...","tags":["#话题", "... 8 items"]},
 "douyin_script":{"title":"...","hook":"...","body":"...","ending":"...","hashtags":["#..."]},
 "zhihu_baijia":{"title":"...","body":"..."}}

Platform rules:
- xiaohongshu（小红书爆款推剧笔记）：title 不超过 20 个汉字，吸睛但不标题党；body 300-600 字，用 Emoji 分段（每段开头一个 Emoji），写清剧情钩子、看点和"适合谁看"，结尾引导收藏/评论；tags 必须正好 8 个以 # 开头的精准话题（剧名、题材、人设、平台相关）。
- douyin_script（抖音/视频号 30~45 秒口播脚本，共约 150-220 字）：hook = 前 3 秒强冲突钩子（一句话制造反差或悬念）；body = 中段剧情推进与反转；ending = 结尾留悬念，引导观众评论区讨论或搜索剧名；口语化短句，适合配音；hashtags 3-5 个。
- zhihu_baijia（知乎/百家号高权重同步版）：问答体或客观剧评体，600-1000 字，理性、有信息量；自然植入剧名以及"在哪看""叫什么名字"等引导词；如需引用原文，写"完整解析：{link}"。
- 不写真实网址，需要链接处一律写 {link}；不出现盗版、网盘、免费下载等字眼；不编造文章没有的剧情。
`)
	} else {
		b.WriteString(`Market: global. Return ONLY JSON with exactly this shape:
{"shorts_script":{"title":"...","hook":"...","body":"...","ending":"...","hashtags":["#..."]},
 "reddit_post":{"subreddit":"r/...","title":"...","body":"..."},
 "pinterest_pin":{"title":"...","description":"...","keywords":["..."]},
 "x_thread":["1/3 ...","2/3 ...","3/3 ..."]}

Platform rules:
- shorts_script (TikTok / YouTube Shorts, 30-45 seconds, about 90-120 words): hook = the first 3 seconds, one high-stakes line that stops the scroll; body = setup plus the cliffhanger; ending = the CTA (search the title / comment which side you are on); 3-5 hashtags.
- reddit_post: a native fan-discussion post for a fitting short-drama / vertical-drama community; no marketing tone, no hype words, end with a genuine question to the community; at most one link, written as "full breakdown: {link}".
- pinterest_pin: title up to 100 characters and keyword-rich; description 200-400 characters, natural SEO copy; 5-10 keywords without #.
- x_thread: exactly 3 tweets, each under 270 characters, numbered 1/3, 2/3, 3/3, 1-3 hashtags per tweet; the last tweet contains {link}.
- Never write real URLs - use {link}. No piracy, free-download or "watch free" hints. Do not invent plot facts.
`)
	}
	return b.String()
}

// GenerateSocial derives the platform copy for one article with a single JSON call.
func (g *Generator) GenerateSocial(ctx context.Context, in SocialInput) (*model.SocialPack, error) {
	market := model.MarketGlobal
	if in.Market == model.MarketCN {
		market = model.MarketCN
	}
	raw, err := g.Client.Ask(ctx, socialSystem(market), promptSocial(in, market))
	if err != nil {
		return nil, fmt.Errorf("social: %w", err)
	}
	pack, err := ParseSocial(raw, market)
	if err != nil {
		return nil, err
	}
	pack.GeneratedAt = time.Now()
	return pack, nil
}

// decodeList accepts a JSON array of strings or {"text": ...} objects, or a
// single string cut by sep. Unexpected shapes yield nil instead of failing the pack.
func decodeList(b []byte, sep func(rune) bool) []string {
	var arr []json.RawMessage
	if err := json.Unmarshal(b, &arr); err == nil {
		var out []string
		for _, item := range arr {
			var s string
			if json.Unmarshal(item, &s) == nil {
				out = append(out, s)
				continue
			}
			var obj struct{ Text, Content, Tweet string }
			if json.Unmarshal(item, &obj) == nil {
				out = append(out, obj.Text+obj.Content+obj.Tweet)
			}
		}
		return out
	}
	var s string
	if json.Unmarshal(b, &s) != nil {
		return nil
	}
	return strings.FieldsFunc(s, sep)
}

// flexList: tags as ["#a","#b"], "#a #b" or "a, b".
type flexList []string

func (f *flexList) UnmarshalJSON(b []byte) error {
	*f = decodeList(b, func(r rune) bool { return r == ',' || r == '，' || r == '、' || r == ' ' || r == '\n' })
	return nil
}

// lineList: tweets as an array or one newline separated string.
type lineList []string

func (f *lineList) UnmarshalJSON(b []byte) error {
	*f = decodeList(b, func(r rune) bool { return r == '\n' })
	return nil
}

type rawNote struct {
	Title string   `json:"title"`
	Body  string   `json:"body"`
	Tags  flexList `json:"tags"`
}

type rawScript struct {
	Title    string   `json:"title"`
	Hook     string   `json:"hook"`
	Body     string   `json:"body"`
	Ending   string   `json:"ending"`
	CTA      string   `json:"cta"`
	Hashtags flexList `json:"hashtags"`
}

type rawPack struct {
	Xiaohongshu  *rawNote   `json:"xiaohongshu"`
	DouyinScript *rawScript `json:"douyin_script"`
	ZhihuBaijia  *rawNote   `json:"zhihu_baijia"`
	ShortsScript *rawScript `json:"shorts_script"`
	RedditPost   *struct {
		Subreddit string `json:"subreddit"`
		Title     string `json:"title"`
		Body      string `json:"body"`
	} `json:"reddit_post"`
	PinterestPin *struct {
		Title       string   `json:"title"`
		Description string   `json:"description"`
		Keywords    flexList `json:"keywords"`
	} `json:"pinterest_pin"`
	XThread lineList `json:"x_thread"`
}

var linkVariantRe = regexp.MustCompile(`(?i)\{\{\s*link\s*\}\}|\[\s*link\s*\]|<\s*link\s*>|\{\s*(?:article_)?(?:link|url)\s*\}`)

// cleanCopy normalises one generated text: link placeholder, AI clichés, piracy lines.
func cleanCopy(s string) string {
	s = linkVariantRe.ReplaceAllString(strings.TrimSpace(s), LinkPlaceholder)
	s, _ = DropPiracyLines(ScrubAIPhrases(s))
	return strings.TrimSpace(s)
}

// normalizeTags trims, de-duplicates and (optionally) prefixes tags with '#'.
func normalizeTags(in []string, max int, hash bool) []string {
	var out []string
	seen := map[string]bool{}
	for _, t := range in {
		t = strings.Trim(strings.TrimSpace(t), "#＃")
		if t == "" || HasPiracyHint(t) {
			continue
		}
		key := strings.ToLower(t)
		if seen[key] {
			continue
		}
		seen[key] = true
		if hash {
			t = "#" + t
		}
		out = append(out, t)
		if len(out) >= max {
			break
		}
	}
	return out
}

func toScript(r *rawScript) *model.VideoScript {
	if r == nil {
		return nil
	}
	ending := r.Ending
	if strings.TrimSpace(ending) == "" {
		ending = r.CTA
	}
	s := &model.VideoScript{
		Title:    cleanCopy(r.Title),
		Hook:     cleanCopy(r.Hook),
		Body:     cleanCopy(r.Body),
		Ending:   cleanCopy(ending),
		Hashtags: normalizeTags(r.Hashtags, 6, true),
	}
	if s.Hook == "" && s.Body == "" {
		return nil
	}
	return s
}

func toNote(r *rawNote, maxTags int) *model.SocialNote {
	if r == nil {
		return nil
	}
	n := &model.SocialNote{Title: cleanCopy(r.Title), Body: cleanCopy(r.Body), Tags: normalizeTags(r.Tags, maxTags, true)}
	if n.Body == "" {
		return nil
	}
	return n
}

// ParseSocial decodes and normalises the model's JSON reply for one market.
// Platforms of the other market are dropped; an entirely empty pack is an error.
func ParseSocial(raw, market string) (*model.SocialPack, error) {
	var r rawPack
	if err := ExtractJSON(raw, &r); err != nil {
		return nil, fmt.Errorf("social: %w", err)
	}
	pack := &model.SocialPack{Market: market}
	if market == model.MarketCN {
		pack.Xiaohongshu = toNote(r.Xiaohongshu, 8)
		pack.DouyinScript = toScript(r.DouyinScript)
		pack.ZhihuBaijia = toNote(r.ZhihuBaijia, 5)
		if pack.Xiaohongshu == nil && pack.DouyinScript == nil && pack.ZhihuBaijia == nil {
			return nil, errors.New("social: model returned an empty pack")
		}
		return pack, nil
	}

	pack.Market = model.MarketGlobal
	pack.ShortsScript = toScript(r.ShortsScript)
	if p := r.RedditPost; p != nil && strings.TrimSpace(p.Body) != "" {
		sub := strings.TrimSpace(p.Subreddit)
		if sub != "" && !strings.HasPrefix(strings.ToLower(sub), "r/") {
			sub = "r/" + strings.TrimPrefix(sub, "/")
		}
		pack.RedditPost = &model.RedditPost{Subreddit: sub, Title: cleanCopy(p.Title), Body: cleanCopy(p.Body)}
	}
	if p := r.PinterestPin; p != nil && strings.TrimSpace(p.Title+p.Description) != "" {
		pack.PinterestPin = &model.PinterestPin{
			Title:       truncateRunes(cleanCopy(p.Title), 100),
			Description: truncateRunes(cleanCopy(p.Description), 500),
			Keywords:    normalizeTags(p.Keywords, 10, false),
		}
	}
	for _, tweet := range r.XThread {
		if tweet = cleanCopy(tweet); tweet != "" && len(pack.XThread) < 3 {
			pack.XThread = append(pack.XThread, tweet)
		}
	}
	if n := len(pack.XThread); n > 0 && !strings.Contains(strings.Join(pack.XThread, "\n"), LinkPlaceholder) {
		pack.XThread[n-1] += " " + LinkPlaceholder
	}
	if pack.ShortsScript == nil && pack.RedditPost == nil && pack.PinterestPin == nil && len(pack.XThread) == 0 {
		return nil, errors.New("social: model returned an empty pack")
	}
	return pack, nil
}
