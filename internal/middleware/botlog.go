package middleware

import (
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/woo/ai-seo-system/internal/model"
	"github.com/woo/ai-seo-system/internal/repository"
)

// Crawler categories shown on the dashboard.
const (
	BotCategorySearch = "search" // traditional search engines
	BotCategoryAI     = "ai"     // LLM training / answer-engine crawlers
	BotCategoryOther  = "other"  // SEO tools and unknown bots
)

// botSignatures maps lower-case User-Agent fragments to a canonical bot name.
// Order matters: the first match wins, so the AI agents (some of which carry
// generic tokens) are checked before the search engines.
var botSignatures = []struct{ needle, name, category string }{
	{"gptbot", "GPTBot", BotCategoryAI},
	{"oai-searchbot", "OAI-SearchBot", BotCategoryAI},
	{"chatgpt-user", "ChatGPT-User", BotCategoryAI},
	{"perplexitybot", "PerplexityBot", BotCategoryAI},
	{"perplexity-user", "PerplexityBot", BotCategoryAI},
	{"claudebot", "ClaudeBot", BotCategoryAI},
	{"claude-user", "ClaudeBot", BotCategoryAI},
	{"claude-searchbot", "ClaudeBot", BotCategoryAI},
	{"claude-web", "ClaudeBot", BotCategoryAI},
	{"anthropic-ai", "ClaudeBot", BotCategoryAI},
	{"google-extended", "Google-Extended", BotCategoryAI},
	{"bytespider", "Bytespider", BotCategoryAI},
	{"petalbot", "PetalBot", BotCategoryAI},
	{"applebot-extended", "Applebot-Extended", BotCategoryAI},
	{"meta-externalagent", "Meta-ExternalAgent", BotCategoryAI},
	{"amazonbot", "Amazonbot", BotCategoryAI},
	{"ccbot", "CCBot", BotCategoryAI},
	{"cohere-ai", "Cohere", BotCategoryAI},
	{"youbot", "YouBot", BotCategoryAI},
	{"duckassistbot", "DuckAssistBot", BotCategoryAI},
	{"deepseekbot", "DeepSeekBot", BotCategoryAI},

	{"googlebot", "Googlebot", BotCategorySearch},
	{"google-inspectiontool", "Googlebot", BotCategorySearch},
	{"googleother", "Googlebot", BotCategorySearch},
	{"adsbot-google", "Googlebot", BotCategorySearch},
	{"mediapartners-google", "Googlebot", BotCategorySearch},
	{"storebot-google", "Googlebot", BotCategorySearch},
	{"bingbot", "Bingbot", BotCategorySearch},
	{"bingpreview", "Bingbot", BotCategorySearch},
	{"msnbot", "Bingbot", BotCategorySearch},
	{"adidxbot", "Bingbot", BotCategorySearch},
	{"baiduspider", "Baiduspider", BotCategorySearch},
	{"yandex", "YandexBot", BotCategorySearch},
	{"sogou", "Sogou", BotCategorySearch},
	{"360spider", "360Spider", BotCategorySearch},
	{"haosouspider", "360Spider", BotCategorySearch},
	{"yisouspider", "YisouSpider", BotCategorySearch},
	{"applebot", "Applebot", BotCategorySearch},
	{"duckduckbot", "DuckDuckBot", BotCategorySearch},
	{"slurp", "Yahoo Slurp", BotCategorySearch},
	{"seznambot", "SeznamBot", BotCategorySearch},
	{"yeti/", "NaverBot", BotCategorySearch},

	{"ahrefsbot", "AhrefsBot", BotCategoryOther},
	{"semrushbot", "SemrushBot", BotCategoryOther},
	{"mj12bot", "MJ12bot", BotCategoryOther},
	{"dotbot", "DotBot", BotCategoryOther},
}

var botCategories = func() map[string]string {
	m := map[string]string{"Quark": BotCategoryAI}
	for _, s := range botSignatures {
		m[s.name] = s.category
	}
	return m
}()

// DetectBot returns the canonical crawler name for a User-Agent, or "".
func DetectBot(ua string) string {
	if ua == "" {
		return ""
	}
	l := strings.ToLower(ua)
	for _, s := range botSignatures {
		if strings.Contains(l, s.needle) {
			return s.name
		}
	}
	// The Quark *browser* sends "Quark/x.y" too; only its crawler says bot/spider.
	if strings.Contains(l, "quark") && (strings.Contains(l, "bot") || strings.Contains(l, "spider")) {
		return "Quark"
	}
	return ""
}

// BotCategory classifies a canonical bot name (as stored in BotLog.Bot).
func BotCategory(name string) string {
	if c, ok := botCategories[name]; ok {
		return c
	}
	return BotCategoryOther
}

// BotLogger records search engine crawler visits asynchronously: requests
// push to a buffered channel (4096) and a single goroutine batch-inserts them
// every 100 rows or 2 seconds, so the crawler hot path never waits on the DB.
//
// The channel is never closed: handlers that outlive the HTTP shutdown window
// may still log, and a send on a closed channel would panic.
type BotLogger struct {
	repo    *repository.BotLogRepo
	ch      chan model.BotLog
	quit    chan struct{}
	done    chan struct{}
	once    sync.Once
	dropped atomic.Uint64
}

func NewBotLogger(repo *repository.BotLogRepo) *BotLogger {
	b := &BotLogger{repo: repo, ch: make(chan model.BotLog, 4096), quit: make(chan struct{}), done: make(chan struct{})}
	go b.loop()
	return b
}

func (b *BotLogger) loop() {
	defer close(b.done)
	const maxBatch = 100
	batch := make([]model.BotLog, 0, maxBatch)
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	flush := func() {
		if len(batch) == 0 {
			return
		}
		if err := b.repo.CreateBatch(batch); err != nil {
			log.Printf("[botlog] insert %d rows: %v", len(batch), err)
		}
		batch = batch[:0]
	}
	add := func(l model.BotLog) {
		batch = append(batch, l)
		if len(batch) >= maxBatch {
			flush()
		}
	}
	for {
		select {
		case l := <-b.ch:
			add(l)
		case <-ticker.C:
			flush()
		case <-b.quit:
			for {
				select {
				case l := <-b.ch:
					add(l)
				default:
					flush()
					return
				}
			}
		}
	}
}

// Dropped returns how many bot log events were silently discarded when the buffer was full.
func (b *BotLogger) Dropped() uint64 { return b.dropped.Load() }

// Close flushes pending rows and stops the writer goroutine. Entries logged
// afterwards are dropped.
func (b *BotLogger) Close() {
	b.once.Do(func() { close(b.quit) })
	<-b.done
}

// Middleware logs requests of known crawlers on tenant sites (after the
// response is written, so the real status code is recorded).
func (b *BotLogger) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Next()

		site := GetSite(c)
		if site == nil {
			return
		}
		ua := c.Request.UserAgent()
		bot := DetectBot(ua)
		if bot == "" {
			return
		}
		now := time.Now()
		entry := model.BotLog{
			SiteID:     site.ID,
			Day:        now.Format("2006-01-02"),
			Bot:        bot,
			UserAgent:  truncate(ua, 500),
			Path:       truncate(c.Request.URL.RequestURI(), 1000),
			StatusCode: c.Writer.Status(),
			IP:         c.ClientIP(),
			CreatedAt:  now,
		}
		select {
		case <-b.quit:
		case b.ch <- entry:
		default: // queue full: drop rather than block crawlers
			b.dropped.Add(1)
		}
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "")
}
