package middleware

import (
	"crypto/sha256"
	"encoding/hex"
	"log"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/woo/ai-seo-system/internal/repository"
)

// VisitLogger records unique non-bot visitors (UV/IP estimates) asynchronously.
// Events are buffered (4096) and flushed every 100 items or 2 seconds so SSR
// never waits on the database. When the queue is full, events are dropped.
type VisitLogger struct {
	repo    *repository.VisitLogRepo
	ch      chan visitEvent
	quit    chan struct{}
	done    chan struct{}
	once    sync.Once
	dropped atomic.Uint64
}

type visitEvent struct {
	SiteID uint
	Day    string
	IPHash string
	Hits   int64
}

func NewVisitLogger(repo *repository.VisitLogRepo) *VisitLogger {
	v := &VisitLogger{repo: repo, ch: make(chan visitEvent, 4096), quit: make(chan struct{}), done: make(chan struct{})}
	go v.loop()
	return v
}

func (v *VisitLogger) loop() {
	defer close(v.done)
	const maxBatch = 100
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	agg := map[string]*visitEvent{}
	flush := func() {
		if len(agg) == 0 {
			return
		}
		batch := make([]repository.VisitTouch, 0, len(agg))
		for _, e := range agg {
			batch = append(batch, repository.VisitTouch{
				SiteID: e.SiteID, Day: e.Day, IPHash: e.IPHash, Hits: e.Hits,
			})
		}
		if err := v.repo.TouchBatch(batch); err != nil {
			log.Printf("[visitlog] touch batch %d: %v", len(batch), err)
		}
		agg = map[string]*visitEvent{}
	}
	add := func(e visitEvent) {
		if e.Hits <= 0 {
			e.Hits = 1
		}
		key := strconv.FormatUint(uint64(e.SiteID), 10) + "|" + e.Day + "|" + e.IPHash
		if cur, ok := agg[key]; ok {
			cur.Hits += e.Hits
			return
		}
		cp := e
		agg[key] = &cp
		if len(agg) >= maxBatch {
			flush()
		}
	}
	for {
		select {
		case e := <-v.ch:
			add(e)
		case <-ticker.C:
			flush()
		case <-v.quit:
			for {
				select {
				case e := <-v.ch:
					add(e)
				default:
					flush()
					return
				}
			}
		}
	}
}

// Dropped returns how many visit events were silently discarded when the buffer was full.
func (v *VisitLogger) Dropped() uint64 { return v.dropped.Load() }

func (v *VisitLogger) Close() {
	v.once.Do(func() { close(v.quit) })
	<-v.done
}

// Middleware records one UV hit per site/day/IP for non-bot tenant traffic.
func (v *VisitLogger) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Next()
		site := GetSite(c)
		if site == nil || IsSystemPath(c.Request.URL.Path) {
			return
		}
		if DetectBot(c.Request.UserAgent()) != "" {
			return
		}
		if c.Writer.Status() >= 400 {
			return
		}
		day := time.Now().Format("2006-01-02")
		sum := sha256.Sum256([]byte(day + "|" + c.ClientIP() + "|" + strconv.FormatUint(uint64(site.ID), 10)))
		ev := visitEvent{SiteID: site.ID, Day: day, IPHash: hex.EncodeToString(sum[:16]), Hits: 1}
		select {
		case <-v.quit:
		case v.ch <- ev:
		default:
			v.dropped.Add(1)
		}
	}
}
