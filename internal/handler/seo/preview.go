package seo

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
)

const previewTTL = 2 * time.Hour

// SignPreview signs a preview link for one article with the server secret.
func SignPreview(secret string, id uint, exp int64) string {
	m := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(m, "preview:%d:%d", id, exp)
	return hex.EncodeToString(m.Sum(nil))
}

// PreviewPath returns a signed, time-limited link that renders any article
// (draft or published) with its site's theme, or with `theme` when given.
// It is served by the Go server itself, so it works before DNS is set up.
func PreviewPath(secret string, id uint, theme string, now time.Time) string {
	exp := now.Add(previewTTL).Unix()
	q := url.Values{"exp": {strconv.FormatInt(exp, 10)}, "sig": {SignPreview(secret, id, exp)}}
	if theme != "" {
		q.Set("theme", theme)
	}
	return fmt.Sprintf("/api/v1/preview/articles/%d?%s", id, q.Encode())
}

func (h *Handler) Preview(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	exp, _ := strconv.ParseInt(c.Query("exp"), 10, 64)
	want := SignPreview(h.cfg.JWTSecret, uint(id), exp)
	if id == 0 || time.Now().Unix() > exp || !hmac.Equal([]byte(want), []byte(c.Query("sig"))) {
		c.String(http.StatusForbidden, "preview link is invalid or expired")
		return
	}
	art, err := h.repos.Articles.Get(uint(id))
	if err != nil {
		c.String(http.StatusNotFound, "article not found")
		return
	}
	site, err := h.repos.Sites.Get(art.SiteID)
	if err != nil {
		c.String(http.StatusNotFound, "site not found")
		return
	}
	theme := site.ThemeName
	if t := c.Query("theme"); t != "" {
		if !h.themeExists(t) {
			c.String(http.StatusBadRequest, "unknown theme")
			return
		}
		theme = t
	}

	p := h.articlePage(c, site, art)
	p.Preview = true
	p.Robots = "noindex,nofollow"
	var buf bytes.Buffer
	if err := h.renderer.Render(&buf, theme, "article", p); err != nil {
		log.Printf("[seo] preview %s/article: %v", theme, err)
		c.String(http.StatusInternalServerError, "template error")
		return
	}
	c.Header("X-Robots-Tag", "noindex, nofollow")
	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusOK, "text/html; charset=utf-8", buf.Bytes())
}

func (h *Handler) themeExists(name string) bool {
	names, err := h.renderer.ThemeNames()
	if err != nil {
		return false
	}
	for _, n := range names {
		if n == name {
			return true
		}
	}
	return false
}
