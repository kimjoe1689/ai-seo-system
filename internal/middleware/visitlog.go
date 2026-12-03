package middleware

import (
	"crypto/sha256"
	"encoding/hex"
	"log"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/woo/ai-seo-system/internal/repository"
)

// VisitLogger records unique non-bot visitors (UV/IP estimates) asynchronously.
type VisitLogger struct {
	repo *repository.VisitLogRepo
	ch   chan visitEvent
	quit chan struct{}
	done chan struct{}
	once sync.Once
}

type visitEvent struct {
	SiteID uint
	Day    string
	IPHash string
}

func NewVisitLogger(repo *repository.VisitLogRepo) *VisitLogger {
	v := &VisitLogger{repo: repo, ch: make(chan visitEvent, 4096), quit: make(chan struct{}), done: make(chan struct{})}
	go v.loop()
	return v
}

func (v *VisitLogger) loop() {
	defer close(v.done)
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	flush := func(batch []visitEvent) {
		for _, e := range batch {
			if err := v.repo.Touch(e.SiteID, e.Day, e.IPHash); err != nil {
				log.Printf("[visitlog] touch: %v", err)
			}
		}
	}
	batch := make([]visitEvent, 0, 100)
	for {
		select {
		case e := <-v.ch:
			batch = append(batch, e)
			if len(batch) >= 100 {
				flush(batch)
				batch = batch[:0]
			}
		case <-ticker.C:
			if len(batch) > 0 {
				flush(batch)
				batch = batch[:0]
			}
		case <-v.quit:
			for {
				select {
				case e := <-v.ch:
					batch = append(batch, e)
				default:
					flush(batch)
					return
				}
			}
		}
	}
}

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
		ev := visitEvent{SiteID: site.ID, Day: day, IPHash: hex.EncodeToString(sum[:16])}
		select {
		case <-v.quit:
		case v.ch <- ev:
		default:
		}
	}
}
