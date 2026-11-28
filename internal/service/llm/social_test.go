package llm

import (
	"context"
	"strings"
	"testing"

	"github.com/woo/ai-seo-system/internal/model"
)

func TestParseSocialCN(t *testing.T) {
	raw := "```json\n" + `{
  "xiaohongshu": {"title": "被换婚后我闪婚了总裁", "body": "🔥 开局就是婚礼换新娘\n总而言之，节奏超快\n全集百度网盘免费下载\n💡 适合爱看甜宠的姐妹，完整解析见 [link]",
    "tags": "#闪婚老公 #甜宠 甜宠 #短剧推荐 #豪门 #反转 #霸总 #追剧 #红果短剧 #多余标签"},
  "douyin_script": {"hook": "婚礼当天，新娘被换了！", "body": "她转身嫁给了一个陌生人，没想到……", "cta": "评论区告诉我你猜到结局了吗？", "hashtags": ["短剧", "#反转"]},
  "zhihu_baijia": {"title": "《闪婚老公》值得看吗？", "body": "先说结论：值得。完整解析：{{link}}"},
  "shorts_script": {"hook": "should be dropped for CN sites", "body": "x"}
}` + "\n```"
	p, err := ParseSocial(raw, model.MarketCN)
	if err != nil {
		t.Fatal(err)
	}
	x := p.Xiaohongshu
	if p.Market != model.MarketCN || x == nil || x.Title != "被换婚后我闪婚了总裁" {
		t.Fatalf("pack: %+v", p)
	}
	if len(x.Tags) != 8 || x.Tags[0] != "#闪婚老公" || x.Tags[1] != "#甜宠" || x.Tags[2] != "#短剧推荐" {
		t.Errorf("xiaohongshu tags should be 8 de-duplicated #tags: %v", x.Tags)
	}
	if strings.Contains(x.Body, "网盘") || strings.Contains(x.Body, "总而言之") || !strings.Contains(x.Body, "{link}") || !strings.Contains(x.Body, "🔥") {
		t.Errorf("xiaohongshu body not cleaned: %q", x.Body)
	}
	d := p.DouyinScript
	if d == nil || d.Hook != "婚礼当天，新娘被换了！" || d.Ending != "评论区告诉我你猜到结局了吗？" || strings.Join(d.Hashtags, " ") != "#短剧 #反转" {
		t.Errorf("douyin script: %+v", d)
	}
	if p.ZhihuBaijia == nil || !strings.HasSuffix(p.ZhihuBaijia.Body, "完整解析：{link}") {
		t.Errorf("zhihu: %+v", p.ZhihuBaijia)
	}
	if p.ShortsScript != nil || p.XThread != nil {
		t.Error("global platforms must be dropped from a CN pack")
	}
}

func TestParseSocialGlobal(t *testing.T) {
	raw := `Here you go:
{"shorts_script":{"title":"Contract Bride","hook":"She married a stranger to save her family.","body":"Then the CEO shows up at the wedding.","ending":"Search Contract Bride and tell me who you'd pick.","hashtags":"#shortdrama #ceo #shortdrama"},
 "reddit_post":{"subreddit":"CDramas","title":"Did anyone else think the ending was rushed?","body":"Just finished it. In conclusion, the leads carried it.\nfull breakdown: {url}"},
 "pinterest_pin":{"title":"Contract Bride ending explained","description":"Where to watch, cast and the ending.","keywords":["#contract bride","ceo romance","Ceo Romance"]},
 "x_thread":[{"text":"1/3 Contract Bride is the most binge-worthy CEO drama this month #shortdrama"},"2/3 The twist at episode 40 changes everything","3/3 Full ending breakdown","4/3 extra"]}`
	p, err := ParseSocial(raw, model.MarketGlobal)
	if err != nil {
		t.Fatal(err)
	}
	if s := p.ShortsScript; s == nil || s.Hook == "" || strings.Join(s.Hashtags, " ") != "#shortdrama #ceo" {
		t.Errorf("shorts: %+v", p.ShortsScript)
	}
	r := p.RedditPost
	if r == nil || r.Subreddit != "r/CDramas" || strings.Contains(r.Body, "In conclusion") || !strings.HasSuffix(r.Body, "{link}") {
		t.Errorf("reddit: %+v", r)
	}
	if pin := p.PinterestPin; pin == nil || strings.Join(pin.Keywords, "|") != "contract bride|ceo romance" {
		t.Errorf("pinterest: %+v", p.PinterestPin)
	}
	if len(p.XThread) != 3 || !strings.HasPrefix(p.XThread[0], "1/3") || !strings.HasSuffix(p.XThread[2], "{link}") {
		t.Errorf("x thread should be 3 tweets ending with the link placeholder: %q", p.XThread)
	}
	if p.Xiaohongshu != nil {
		t.Error("CN platforms must be dropped from a global pack")
	}

	if _, err := ParseSocial(`{"xiaohongshu":{"title":"t","body":"b"}}`, model.MarketGlobal); err == nil {
		t.Error("a pack without any platform of the market should fail")
	}
	if _, err := ParseSocial("no json here", model.MarketCN); err == nil {
		t.Error("invalid reply should fail")
	}
}

func TestGenerateSocialPromptPerMarket(t *testing.T) {
	var prompts []string
	srv := fakeChat(t, func(prompt string) string {
		prompts = append(prompts, prompt)
		if strings.Contains(prompt, `"xiaohongshu"`) {
			return `{"xiaohongshu":{"title":"标题","body":"正文","tags":["a"]},"douyin_script":{"hook":"钩子","body":"反转","ending":"悬念"},"zhihu_baijia":{"title":"问","body":"答"}}`
		}
		return `{"shorts_script":{"hook":"h","body":"b","ending":"e"},"x_thread":["1/3 a","2/3 b","3/3 c {link}"]}`
	})
	defer srv.Close()
	g := &Generator{Client: NewClient(Config{BaseURL: srv.URL, APIKey: "k", Model: "m"})}
	in := SocialInput{Language: "zh-CN", SiteName: "短剧站", Title: "《闪婚老公》大结局", Markdown: "正文",
		Drama: &model.DramaMeta{Kind: model.DramaKindSeries, Title: "闪婚老公", Episodes: 80, Platforms: []string{"红果短剧"}}}

	in.Market = model.MarketCN
	cn, err := g.GenerateSocial(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if cn.Market != model.MarketCN || cn.Xiaohongshu == nil || cn.GeneratedAt.IsZero() {
		t.Fatalf("cn pack: %+v", cn)
	}
	for _, want := range []string{"Simplified Chinese", "小红书", "抖音", "知乎", "8 个", "episodes: 80", "红果短剧", "{link}"} {
		if !strings.Contains(prompts[0], want) {
			t.Errorf("CN social prompt is missing %q", want)
		}
	}

	in.Market, in.Language = model.MarketGlobal, "en"
	gl, err := g.GenerateSocial(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if gl.Market != model.MarketGlobal || gl.ShortsScript == nil || len(gl.XThread) != 3 {
		t.Fatalf("global pack: %+v", gl)
	}
	for _, want := range []string{"English", "TikTok / YouTube Shorts", "reddit_post", "pinterest_pin", "exactly 3 tweets", "{link}"} {
		if !strings.Contains(prompts[1], want) {
			t.Errorf("global social prompt is missing %q", want)
		}
	}
}
