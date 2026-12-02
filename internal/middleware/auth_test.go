package middleware

import (
	"net/http"
	"net/http/httptest"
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
