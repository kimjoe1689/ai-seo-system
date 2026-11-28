// Package cache is a tiny in-process TTL cache used for sitemap XML,
// rendered pages and host -> site lookups.
package cache

import (
	"strconv"
	"strings"
	"sync"
	"time"
)

type entry struct {
	val     any
	expires time.Time
}

type Cache struct {
	mu    sync.RWMutex
	items map[string]entry

	stop     chan struct{}
	stopOnce sync.Once
}

func New() *Cache {
	c := &Cache{items: make(map[string]entry), stop: make(chan struct{})}
	go c.janitor()
	return c
}

// Close stops the expiry goroutine. The cache stays usable afterwards.
func (c *Cache) Close() {
	c.stopOnce.Do(func() { close(c.stop) })
}

func (c *Cache) Get(key string) (any, bool) {
	c.mu.RLock()
	e, ok := c.items[key]
	c.mu.RUnlock()
	if !ok || time.Now().After(e.expires) {
		return nil, false
	}
	return e.val, true
}

func (c *Cache) Set(key string, val any, ttl time.Duration) {
	c.mu.Lock()
	c.items[key] = entry{val: val, expires: time.Now().Add(ttl)}
	c.mu.Unlock()
}

func (c *Cache) Delete(key string) {
	c.mu.Lock()
	delete(c.items, key)
	c.mu.Unlock()
}

// DeletePrefix removes every key starting with prefix.
func (c *Cache) DeletePrefix(prefix string) {
	c.mu.Lock()
	for k := range c.items {
		if strings.HasPrefix(k, prefix) {
			delete(c.items, k)
		}
	}
	c.mu.Unlock()
}

func (c *Cache) Flush() {
	c.mu.Lock()
	c.items = make(map[string]entry)
	c.mu.Unlock()
}

func (c *Cache) janitor() {
	t := time.NewTicker(2 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-c.stop:
			return
		case <-t.C:
			c.purgeExpired(time.Now())
		}
	}
}

func (c *Cache) purgeExpired(now time.Time) {
	c.mu.Lock()
	for k, e := range c.items {
		if now.After(e.expires) {
			delete(c.items, k)
		}
	}
	c.mu.Unlock()
}

// ---- key helpers shared across packages ----

// SitePrefix is the key prefix for everything cached on behalf of one site
// (rendered pages and sitemap). Invalidate it with DeletePrefix.
func SitePrefix(siteID uint) string { return "site:" + strconv.FormatUint(uint64(siteID), 10) + ":" }
