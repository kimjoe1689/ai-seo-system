// Package middleware holds the Gin middlewares: Host based site routing,
// JWT authentication, crawler logging and CORS.
package middleware

import (
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/woo/ai-seo-system/internal/cache"
	"github.com/woo/ai-seo-system/internal/model"
	"github.com/woo/ai-seo-system/internal/repository"
)

const ctxSiteKey = "site"

// HostCachePrefix is the cache key prefix for host -> site lookups
// (flush it with cache.DeletePrefix after editing sites).
const HostCachePrefix = "host:"

// IsSystemPath reports whether a request belongs to the API / admin console
// instead of a tenant website.
func IsSystemPath(path string) bool {
	return path == "/api" || strings.HasPrefix(path, "/api/") ||
		path == "/admin" || strings.HasPrefix(path, "/admin/") ||
		path == "/assets" || strings.HasPrefix(path, "/assets/") ||
		path == "/healthz" || path == "/readyz"
}

// NormalizeHost lower-cases the Host header and strips port / trailing dot.
func NormalizeHost(host string) string {
	host = strings.ToLower(strings.TrimSpace(host))
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.TrimSuffix(host, ".")
	return strings.Trim(host, "[]")
}

type siteEntry struct{ site *model.Site } // nil site => negative cache

// SiteResolver is the multi-tenant router: for every non /api and /admin
// request it matches the Host header to a Site row and stores it in the
// Gin context. Unknown or disabled domains get a 404.
func SiteResolver(repos *repository.Repos, c *cache.Cache) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		if IsSystemPath(ctx.Request.URL.Path) {
			ctx.Next()
			return
		}
		host := NormalizeHost(ctx.Request.Host)
		site := lookupSite(repos, c, host)
		if site == nil || !site.IsActive() {
			ctx.Header("Cache-Control", "no-store")
			ctx.String(http.StatusNotFound, "site not found")
			ctx.Abort()
			return
		}
		ctx.Set(ctxSiteKey, site)
		ctx.Next()
	}
}

func lookupSite(repos *repository.Repos, c *cache.Cache, host string) *model.Site {
	key := HostCachePrefix + host
	if v, ok := c.Get(key); ok {
		return v.(siteEntry).site
	}

	candidates := []string{host}
	if strings.HasPrefix(host, "www.") {
		candidates = append(candidates, strings.TrimPrefix(host, "www."))
	} else {
		candidates = append(candidates, "www."+host)
	}

	var found *model.Site
	for _, d := range candidates {
		s, err := repos.Sites.GetByDomain(d)
		if err == nil {
			found = s
			break
		}
		if err != gorm.ErrRecordNotFound {
			return nil // transient DB error: do not cache
		}
	}
	ttl := 30 * time.Second
	if found == nil {
		ttl = 10 * time.Second
	}
	c.Set(key, siteEntry{found}, ttl)
	return found
}

// GetSite returns the tenant resolved by SiteResolver (nil on system paths).
func GetSite(ctx *gin.Context) *model.Site {
	if v, ok := ctx.Get(ctxSiteKey); ok {
		return v.(*model.Site)
	}
	return nil
}

// SetSite is used by tests / internal callers.
func SetSite(ctx *gin.Context, s *model.Site) { ctx.Set(ctxSiteKey, s) }
