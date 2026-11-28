package cache

import (
	"strconv"
	"sync"
	"testing"
	"time"
)

func TestCacheConcurrentAccessAndClose(t *testing.T) {
	c := New()
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				k := SitePrefix(uint(g)) + strconv.Itoa(i)
				c.Set(k, i, time.Minute)
				if v, ok := c.Get(k); !ok || v.(int) != i {
					t.Errorf("get %s = %v %v", k, v, ok)
					return
				}
				if i%50 == 0 {
					c.DeletePrefix(SitePrefix(uint(g)))
				}
			}
		}(g)
	}
	wg.Wait()

	c.Set("short", 1, time.Millisecond)
	time.Sleep(5 * time.Millisecond)
	if _, ok := c.Get("short"); ok {
		t.Error("expired entry returned")
	}
	c.purgeExpired(time.Now())
	c.mu.RLock()
	_, still := c.items["short"]
	c.mu.RUnlock()
	if still {
		t.Error("purgeExpired kept an expired entry")
	}

	c.Close()
	c.Close() // idempotent
	c.Set("after", 1, time.Minute)
	if _, ok := c.Get("after"); !ok {
		t.Error("cache unusable after Close")
	}
}
