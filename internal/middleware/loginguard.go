package middleware

import (
	"strings"
	"sync"
	"time"
)

// LoginGuard limits failed admin login attempts. It tracks two independent
// keys: the client IP and the (lower-cased) username. Once either key reaches
// its failure limit inside the window, that key is locked for the lockout
// duration and every login attempt sharing it is rejected before the password
// is checked.
//
// Failures are recorded for any username string, existing or not, so the
// response does not reveal which accounts exist.
//
// State is in-memory: it protects a single server process. Run several
// replicas behind a load balancer and the limits apply per replica.
type LoginGuard struct {
	mu        sync.Mutex
	entries   map[string]*guardEntry
	maxIP     int
	maxUser   int
	window    time.Duration
	lockout   time.Duration
	now       func() time.Time
	nextSweep time.Time
}

type guardEntry struct {
	fails       int
	windowStart time.Time
	lockedUntil time.Time
}

// NewLoginGuard builds a guard. maxIP and maxUser are the number of failures
// allowed per window before the key is locked for lockout.
func NewLoginGuard(maxIP, maxUser int, window, lockout time.Duration) *LoginGuard {
	return &LoginGuard{
		entries: make(map[string]*guardEntry),
		maxIP:   maxIP,
		maxUser: maxUser,
		window:  window,
		lockout: lockout,
		now:     time.Now,
	}
}

// DefaultLoginGuard returns the limits used by the admin login endpoint:
// 10 failures per IP and 20 per username within 15 minutes lock that key for 15 minutes.
func DefaultLoginGuard() *LoginGuard {
	return NewLoginGuard(10, 20, 15*time.Minute, 15*time.Minute)
}

func ipKey(ip string) string     { return "ip:" + ip }
func userKey(name string) string { return "user:" + strings.ToLower(strings.TrimSpace(name)) }

// Blocked returns how long the caller must wait before the next attempt, or 0
// when the attempt may proceed.
func (g *LoginGuard) Blocked(ip, username string) time.Duration {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	var wait time.Duration
	for _, k := range []string{ipKey(ip), userKey(username)} {
		if e, ok := g.entries[k]; ok && e.lockedUntil.After(now) {
			if d := e.lockedUntil.Sub(now); d > wait {
				wait = d
			}
		}
	}
	return wait
}

// Failure records a failed login for both keys.
func (g *LoginGuard) Failure(ip, username string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	g.sweep(now)
	g.bump(ipKey(ip), g.maxIP, now)
	g.bump(userKey(username), g.maxUser, now)
}

// Success clears the failure history for both keys.
func (g *LoginGuard) Success(ip, username string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.entries, ipKey(ip))
	delete(g.entries, userKey(username))
}

func (g *LoginGuard) bump(key string, limit int, now time.Time) {
	e, ok := g.entries[key]
	if !ok {
		e = &guardEntry{windowStart: now}
		g.entries[key] = e
	}
	if now.Sub(e.windowStart) > g.window {
		e.fails = 0
		e.windowStart = now
	}
	e.fails++
	if e.fails >= limit {
		e.lockedUntil = now.Add(g.lockout)
		e.fails = 0
		e.windowStart = now
	}
}

// sweep drops entries that can no longer affect a decision. It runs at most
// once a minute so Failure stays O(1) amortised.
func (g *LoginGuard) sweep(now time.Time) {
	if now.Before(g.nextSweep) {
		return
	}
	g.nextSweep = now.Add(time.Minute)
	for k, e := range g.entries {
		if now.Sub(e.windowStart) > g.window && !e.lockedUntil.After(now) {
			delete(g.entries, k)
		}
	}
}
