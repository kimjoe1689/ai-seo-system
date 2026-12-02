package middleware

import "testing"

func TestDetectBot(t *testing.T) {
	cases := map[string]string{
		"Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)":                                    "Googlebot",
		"Mozilla/5.0 AppleWebKit/537.36 (compatible; bingbot/2.0; +http://www.bing.com/bingbot.htm)":                  "Bingbot",
		"Mozilla/5.0 (compatible; Baiduspider/2.0; +http://www.baidu.com/search/spider.html)":                         "Baiduspider",
		"Mozilla/5.0 (Linux; Android 5.0) AppleWebKit/537.36 (compatible; Bytespider; spider-feedback@bytedance.com)": "Bytespider",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/120 Safari/537.36":                       "",
		"": "",
	}
	for ua, want := range cases {
		if got := DetectBot(ua); got != want {
			t.Errorf("DetectBot(%q) = %q, want %q", ua, got, want)
		}
	}
}

func TestDetectAICrawlers(t *testing.T) {
	cases := []struct{ ua, bot, category string }{
		{"Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; GPTBot/1.2; +https://openai.com/gptbot)", "GPTBot", BotCategoryAI},
		{"Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko); compatible; OAI-SearchBot/1.0; +https://openai.com/searchbot", "OAI-SearchBot", BotCategoryAI},
		{"Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko); compatible; ChatGPT-User/1.0; +https://openai.com/bot", "ChatGPT-User", BotCategoryAI},
		{"Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; PerplexityBot/1.0; +https://perplexity.ai/perplexitybot)", "PerplexityBot", BotCategoryAI},
		{"Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; ClaudeBot/1.0; +claudebot@anthropic.com)", "ClaudeBot", BotCategoryAI},
		{"Mozilla/5.0 (compatible; Google-Extended)", "Google-Extended", BotCategoryAI},
		{"Mozilla/5.0 (Linux; Android 5.0) AppleWebKit/537.36 (compatible; Bytespider; spider-feedback@bytedance.com)", "Bytespider", BotCategoryAI},
		{"Mozilla/5.0 (compatible;PetalBot;+https://webmaster.petalsearch.com/site/petalbot)", "PetalBot", BotCategoryAI},
		{"Mozilla/5.0 (compatible; Quark-Spider/1.0; +https://quark.sm.cn/)", "Quark", BotCategoryAI},
		{"Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)", "Googlebot", BotCategorySearch},
		{"Mozilla/5.0 (compatible; Baiduspider/2.0; +http://www.baidu.com/search/spider.html)", "Baiduspider", BotCategorySearch},
		{"Mozilla/5.0 (compatible; AhrefsBot/7.0; +http://ahrefs.com/robot/)", "AhrefsBot", BotCategoryOther},
		// Real people browsing with the Quark app must not be counted as a crawler.
		{"Mozilla/5.0 (Linux; U; Android 13; zh-CN; V2241A) AppleWebKit/537.36 Chrome/100.0 Quark/6.9.1.432 Mobile Safari/537.36", "", ""},
	}
	for _, c := range cases {
		got := DetectBot(c.ua)
		if got != c.bot {
			t.Errorf("DetectBot(%q) = %q, want %q", c.ua, got, c.bot)
			continue
		}
		if got != "" && BotCategory(got) != c.category {
			t.Errorf("BotCategory(%q) = %q, want %q", got, BotCategory(got), c.category)
		}
	}
	if BotCategory("SomethingNew") != BotCategoryOther {
		t.Error("unknown bots should fall into other")
	}
}

func TestNormalizeHost(t *testing.T) {
	cases := map[string]string{
		"Example.COM":        "example.com",
		"example.com:8080":   "example.com",
		"example.com.":       "example.com",
		"[::1]:8080":         "::1",
		"  www.Example.com ": "www.example.com",
	}
	for in, want := range cases {
		if got := NormalizeHost(in); got != want {
			t.Errorf("NormalizeHost(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestIsSystemPath(t *testing.T) {
	for p, want := range map[string]bool{
		"/api/v1/sites": true, "/admin": true, "/admin/x": true, "/healthz": true, "/readyz": true,
		"/": false, "/post/api": false, "/administrator": false,
	} {
		if IsSystemPath(p) != want {
			t.Errorf("IsSystemPath(%q) != %v", p, want)
		}
	}
}
