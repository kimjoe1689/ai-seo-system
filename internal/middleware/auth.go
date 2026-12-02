package middleware

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
)

const (
	ctxUserID   = "uid"
	ctxUsername = "username"

	// AuthCookieName is the HttpOnly cookie that carries the admin JWT.
	// Path is restricted to /api/ so the public SEO pages never see it.
	AuthCookieName = "aiseo_token"
	authCookiePath = "/api/"
)

type Claims struct {
	UserID   uint   `json:"uid"`
	Username string `json:"username"`
	// TokenVersion must match users.token_version at request time, so that a
	// password change or logout revokes tokens issued earlier.
	TokenVersion uint `json:"tv"`
	jwt.RegisteredClaims
}

func IssueToken(secret string, userID uint, username string, tokenVersion uint, ttl time.Duration) (string, error) {
	now := time.Now()
	claims := Claims{
		UserID: userID, Username: username, TokenVersion: tokenVersion,
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
}

// TokenChecker reports whether a token issued for userID at tokenVersion is
// still valid (the user exists and the version has not been revoked).
type TokenChecker func(userID, tokenVersion uint) bool

// cookieSecure decides whether the auth cookie gets the Secure flag.
// Prefer the reverse-proxy scheme when present; fall back to the TLS state.
func cookieSecure(c *gin.Context) bool {
	switch strings.ToLower(c.GetHeader("X-Forwarded-Proto")) {
	case "https":
		return true
	case "http":
		return false
	}
	return c.Request.TLS != nil
}

// SetAuthCookie writes the JWT as an HttpOnly cookie scoped to /api/.
func SetAuthCookie(c *gin.Context, token string, ttl time.Duration) {
	maxAge := int(ttl.Seconds())
	if maxAge < 1 {
		maxAge = 1
	}
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(AuthCookieName, token, maxAge, authCookiePath, "", cookieSecure(c), true)
}

// ClearAuthCookie expires the auth cookie.
func ClearAuthCookie(c *gin.Context) {
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(AuthCookieName, "", -1, authCookiePath, "", cookieSecure(c), true)
}

// extractBearerOrCookie returns the JWT from Authorization: Bearer or the auth cookie.
func extractBearerOrCookie(c *gin.Context) string {
	if h := c.GetHeader("Authorization"); h != "" {
		if token, ok := strings.CutPrefix(h, "Bearer "); ok {
			if token = strings.TrimSpace(token); token != "" {
				return token
			}
		}
	}
	if token, err := c.Cookie(AuthCookieName); err == nil {
		return strings.TrimSpace(token)
	}
	return ""
}

// JWTAuth protects the admin REST API with a Bearer token or the auth cookie.
func JWTAuth(secret string, check TokenChecker) gin.HandlerFunc {
	return func(c *gin.Context) {
		tokenStr := extractBearerOrCookie(c)
		if tokenStr == "" {
			abortUnauthorized(c, "missing bearer token")
			return
		}
		var claims Claims
		tok, err := jwt.ParseWithClaims(tokenStr, &claims, func(t *jwt.Token) (any, error) {
			return []byte(secret), nil
		}, jwt.WithValidMethods([]string{"HS256"}))
		if err != nil || !tok.Valid {
			abortUnauthorized(c, "invalid or expired token")
			return
		}
		if check != nil && !check(claims.UserID, claims.TokenVersion) {
			abortUnauthorized(c, "invalid or expired token")
			return
		}
		c.Set(ctxUserID, claims.UserID)
		c.Set(ctxUsername, claims.Username)
		c.Next()
	}
}

func abortUnauthorized(c *gin.Context, msg string) {
	c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": msg})
}

func UserID(c *gin.Context) uint { return c.GetUint(ctxUserID) }

// SecurityHeaders adds Content-Security-Policy for the admin console and API.
// Admin pages allow same-origin scripts and unsafe-inline styles (Tailwind/Radix).
// API responses get a lock-down policy since they only return JSON.
func SecurityHeaders() gin.HandlerFunc {
	const adminCSP = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'self'; frame-ancestors 'none'; form-action 'self'"
	const apiCSP = "default-src 'none'; frame-ancestors 'none'; base-uri 'none'"
	return func(c *gin.Context) {
		path := c.Request.URL.Path
		switch {
		case path == "/admin" || strings.HasPrefix(path, "/admin/"):
			c.Header("Content-Security-Policy", adminCSP)
			c.Header("X-Content-Type-Options", "nosniff")
			c.Header("Referrer-Policy", "same-origin")
		case strings.HasPrefix(path, "/api/"):
			c.Header("Content-Security-Policy", apiCSP)
			c.Header("X-Content-Type-Options", "nosniff")
			c.Header("Referrer-Policy", "no-referrer")
		}
		c.Next()
	}
}

// CORS enables cross-origin calls from the listed origins (dev setups where
// the Vite dev server is not proxied). Empty list disables it.
func CORS(origins string) gin.HandlerFunc {
	allowed := map[string]bool{}
	for _, o := range strings.Split(origins, ",") {
		if o = strings.TrimSpace(o); o != "" {
			allowed[o] = true
		}
	}
	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if origin != "" && (allowed["*"] || allowed[origin]) && strings.HasPrefix(c.Request.URL.Path, "/api/") {
			c.Header("Access-Control-Allow-Origin", origin)
			c.Header("Vary", "Origin")
			c.Header("Access-Control-Allow-Headers", "Authorization, Content-Type")
			c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			if allowed[origin] && !allowed["*"] {
				// Cookie-based auth needs credentials; wildcards cannot use them.
				c.Header("Access-Control-Allow-Credentials", "true")
			}
			if c.Request.Method == http.MethodOptions {
				c.AbortWithStatus(http.StatusNoContent)
				return
			}
		}
		c.Next()
	}
}
