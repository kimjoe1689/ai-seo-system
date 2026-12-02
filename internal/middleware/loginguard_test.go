package middleware

import (
	"testing"
	"time"
)

// fakeClock returns a guard whose clock the test controls.
func fakeClock(g *LoginGuard) *time.Time {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	g.now = func() time.Time { return now }
	return &now
}

func TestLoginGuardLocksIPAfterLimit(t *testing.T) {
	g := NewLoginGuard(3, 100, time.Minute, 10*time.Minute)
	clock := fakeClock(g)

	for i := 0; i < 2; i++ {
		g.Failure("1.2.3.4", "admin")
	}
	if g.Blocked("1.2.3.4", "admin") != 0 {
		t.Fatal("two failures should not lock a limit of three")
	}
	g.Failure("1.2.3.4", "admin")
	if got := g.Blocked("1.2.3.4", "admin"); got != 10*time.Minute {
		t.Fatalf("locked for %v, want 10m", got)
	}
	if g.Blocked("5.6.7.8", "admin") != 0 {
		t.Error("another IP must not inherit the lock on the IP key")
	}

	*clock = clock.Add(10 * time.Minute)
	if g.Blocked("1.2.3.4", "admin") != 0 {
		t.Error("lock should expire after the lockout duration")
	}
}

func TestLoginGuardLocksUsernameAcrossIPs(t *testing.T) {
	g := NewLoginGuard(100, 2, time.Minute, time.Minute)
	fakeClock(g)

	g.Failure("10.0.0.1", "Admin")
	g.Failure("10.0.0.2", " admin ")
	if g.Blocked("10.0.0.3", "ADMIN") == 0 {
		t.Error("username key should lock regardless of IP and case")
	}
}

func TestLoginGuardWindowResetsCount(t *testing.T) {
	g := NewLoginGuard(3, 100, time.Minute, time.Minute)
	clock := fakeClock(g)

	g.Failure("1.1.1.1", "u")
	g.Failure("1.1.1.1", "u")
	*clock = clock.Add(2 * time.Minute)
	g.Failure("1.1.1.1", "u")
	if g.Blocked("1.1.1.1", "u") != 0 {
		t.Error("failures outside the window must not accumulate")
	}
}

func TestLoginGuardSuccessClearsHistory(t *testing.T) {
	g := NewLoginGuard(2, 100, time.Minute, time.Minute)
	fakeClock(g)

	g.Failure("2.2.2.2", "u")
	g.Success("2.2.2.2", "u")
	g.Failure("2.2.2.2", "u")
	if g.Blocked("2.2.2.2", "u") != 0 {
		t.Error("a successful login should reset the failure count")
	}
}

func TestLoginGuardSweepRemovesStaleEntries(t *testing.T) {
	g := NewLoginGuard(10, 10, time.Minute, time.Minute)
	clock := fakeClock(g)

	g.Failure("3.3.3.3", "old")
	*clock = clock.Add(5 * time.Minute)
	g.Failure("4.4.4.4", "new") // triggers a sweep

	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.entries[ipKey("3.3.3.3")]; ok {
		t.Error("stale IP entry should have been swept")
	}
	if _, ok := g.entries[ipKey("4.4.4.4")]; !ok {
		t.Error("fresh IP entry must be kept")
	}
}
