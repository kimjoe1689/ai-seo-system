package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestJWTAuthChecksTokenVersion(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const secret = "test-secret"

	current := uint(2)
	check := func(userID, tv uint) bool { return userID == 1 && tv == current }

	r := gin.New()
	r.GET("/x", JWTAuth(secret, check), func(c *gin.Context) { c.Status(http.StatusOK) })

	call := func(token string) int {
		req := httptest.NewRequest(http.MethodGet, "/x", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code
	}

	stale, _ := IssueToken(secret, 1, "admin", 1, time.Hour)
	if got := call(stale); got != http.StatusUnauthorized {
		t.Errorf("stale token version: status %d, want 401", got)
	}

	valid, _ := IssueToken(secret, 1, "admin", 2, time.Hour)
	if got := call(valid); got != http.StatusOK {
		t.Errorf("current token version: status %d, want 200", got)
	}

	wrongSecret, _ := IssueToken("other-secret", 1, "admin", 2, time.Hour)
	if got := call(wrongSecret); got != http.StatusUnauthorized {
		t.Errorf("token signed with another secret: status %d, want 401", got)
	}
}

func TestJWTAuthAcceptsCookie(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const secret = "test-secret"
	token, err := IssueToken(secret, 1, "admin", 0, time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	r := gin.New()
	r.GET("/x", JWTAuth(secret, nil), func(c *gin.Context) {
		if UserID(c) != 1 {
			t.Errorf("uid = %d", UserID(c))
		}
		c.Status(http.StatusOK)
	})

	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.AddCookie(&http.Cookie{Name: AuthCookieName, Value: token})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("cookie auth status %d", w.Code)
	}
}

func TestSetAndClearAuthCookie(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/login", func(c *gin.Context) {
		SetAuthCookie(c, "tok", time.Hour)
		c.Status(http.StatusOK)
	})
	r.POST("/logout", func(c *gin.Context) {
		ClearAuthCookie(c)
		c.Status(http.StatusOK)
	})

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/login", nil))
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != AuthCookieName || !cookies[0].HttpOnly || cookies[0].Path != "/api/" {
		t.Fatalf("set cookie = %+v", cookies)
	}

	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, httptest.NewRequest(http.MethodPost, "/logout", nil))
	cleared := w2.Result().Cookies()
	if len(cleared) != 1 || cleared[0].MaxAge >= 0 && cleared[0].Value != "" {
		// Go's cookie parser may report MaxAge 0 for deletion; Value must be empty.
		if len(cleared) != 1 || cleared[0].Value != "" {
			t.Fatalf("clear cookie = %+v", cleared)
		}
	}
}

func TestSecurityHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(SecurityHeaders())
	r.GET("/admin/", func(c *gin.Context) { c.Status(http.StatusOK) })
	r.GET("/api/v1/x", func(c *gin.Context) { c.Status(http.StatusOK) })
	r.GET("/", func(c *gin.Context) { c.Status(http.StatusOK) })

	admin := httptest.NewRecorder()
	r.ServeHTTP(admin, httptest.NewRequest(http.MethodGet, "/admin/", nil))
	csp := admin.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src 'self'") || !strings.Contains(csp, "style-src 'self' 'unsafe-inline'") {
		t.Fatalf("admin CSP = %q", csp)
	}

	api := httptest.NewRecorder()
	r.ServeHTTP(api, httptest.NewRequest(http.MethodGet, "/api/v1/x", nil))
	if api.Header().Get("Content-Security-Policy") != "default-src 'none'; frame-ancestors 'none'; base-uri 'none'" {
		t.Fatalf("api CSP = %q", api.Header().Get("Content-Security-Policy"))
	}

	pub := httptest.NewRecorder()
	r.ServeHTTP(pub, httptest.NewRequest(http.MethodGet, "/", nil))
	if pub.Header().Get("Content-Security-Policy") != "" {
		t.Fatal("public pages must not get the admin/API CSP")
	}
}
