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

// JWTAuth protects the admin REST API with a Bearer token.
func JWTAuth(secret string, check TokenChecker) gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.GetHeader("Authorization")
		tokenStr, ok := strings.CutPrefix(h, "Bearer ")
		if !ok || tokenStr == "" {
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
			if c.Request.Method == http.MethodOptions {
				c.AbortWithStatus(http.StatusNoContent)
				return
			}
		}
		c.Next()
	}
}
