package app

import (
	"net/http"
	"testing"

	"github.com/woo/ai-seo-system/internal/middleware"
)

func TestPasswordChangeRevokesOldTokens(t *testing.T) {
	_, c := newTestApp(t)
	oldToken := c.token
	c.json("GET", "/api/v1/auth/me", nil, http.StatusOK)

	out := c.json("POST", "/api/v1/auth/password", map[string]string{
		"old_password": "password123",
		"new_password": "new-password-456",
	}, http.StatusOK)
	newToken, _ := out["token"].(string)
	if newToken == "" {
		t.Fatal("password change should return a fresh token for the current session")
	}

	c.token = oldToken
	if w := c.do("GET", "/api/v1/auth/me", nil, ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("token issued before the password change must be rejected, got %d", w.Code)
	}

	c.token = newToken
	c.json("GET", "/api/v1/auth/me", nil, http.StatusOK)

	c.token = ""
	c.json("POST", "/api/v1/auth/login", map[string]string{"username": "admin", "password": "password123"}, http.StatusUnauthorized)
	c.json("POST", "/api/v1/auth/login", map[string]string{"username": "admin", "password": "new-password-456"}, http.StatusOK)
}

func TestLogoutRevokesToken(t *testing.T) {
	_, c := newTestApp(t)
	token := c.token
	c.json("POST", "/api/v1/auth/logout", nil, http.StatusOK)

	c.token = token
	if w := c.do("GET", "/api/v1/sites", nil, ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("logged-out token must be rejected, got %d", w.Code)
	}
}

func TestLoginSetsHttpOnlyCookie(t *testing.T) {
	_, c := newTestApp(t)
	c.token = ""
	w := c.do("POST", "/api/v1/auth/login", map[string]string{"username": "admin", "password": "password123"}, "")
	if w.Code != http.StatusOK {
		t.Fatalf("login status %d: %s", w.Code, w.Body.String())
	}
	var authCookie *http.Cookie
	for _, cookie := range w.Result().Cookies() {
		if cookie.Name == middleware.AuthCookieName {
			authCookie = cookie
			break
		}
	}
	if authCookie == nil {
		t.Fatal("login response missing auth cookie")
	}
	if !authCookie.HttpOnly || authCookie.Path != "/api/" {
		t.Fatalf("cookie flags: %+v", authCookie)
	}
	c.token = ""
	me := c.doWithCookie("GET", "/api/v1/auth/me", authCookie)
	if me.Code != http.StatusOK {
		t.Fatalf("cookie session: status %d body %s", me.Code, me.Body.String())
	}
}

func TestLoginLockoutAfterRepeatedFailures(t *testing.T) {
	_, c := newTestApp(t)
	c.token = ""
	bad := map[string]string{"username": "admin", "password": "wrong-password"}
	good := map[string]string{"username": "admin", "password": "password123"}

	// The IP limit is 10 failures per window: the 10th failure locks the key.
	for i := 0; i < 10; i++ {
		if w := c.do("POST", "/api/v1/auth/login", bad, ""); w.Code != http.StatusUnauthorized {
			t.Fatalf("failure %d: status %d, want 401", i+1, w.Code)
		}
	}
	w := c.do("POST", "/api/v1/auth/login", good, "")
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("locked client must get 429 even with the right password, got %d", w.Code)
	}
	if w.Header().Get("Retry-After") == "" {
		t.Error("429 response should include Retry-After")
	}
}
