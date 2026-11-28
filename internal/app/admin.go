package app

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"
)

// registerAdmin serves the built React console (web/dist) under /admin with
// single page application fallback.
func registerAdmin(r *gin.Engine, distDir string) {
	r.GET("/admin", func(c *gin.Context) { c.Redirect(http.StatusMovedPermanently, "/admin/") })
	r.GET("/admin/*filepath", func(c *gin.Context) {
		index := filepath.Join(distDir, "index.html")
		if _, err := os.Stat(index); err != nil {
			c.Data(http.StatusServiceUnavailable, "text/plain; charset=utf-8",
				[]byte("Admin console is not built yet.\nRun `make web-build` (or `cd web && npm install && npm run build`),\nor use the Vite dev server: `make web-dev` -> http://localhost:5173/admin/\n"))
			return
		}
		rel := strings.TrimPrefix(filepath.ToSlash(filepath.Clean("/"+c.Param("filepath"))), "/")
		if rel != "" {
			full := filepath.Join(distDir, filepath.FromSlash(rel))
			if st, err := os.Stat(full); err == nil && !st.IsDir() {
				if strings.HasPrefix(rel, "assets/") {
					c.Header("Cache-Control", "public, max-age=31536000, immutable")
				}
				c.File(full)
				return
			}
			// A missing asset must be a real 404, not the SPA shell.
			if strings.HasPrefix(rel, "assets/") || filepath.Ext(rel) != "" {
				c.Status(http.StatusNotFound)
				return
			}
		}
		c.Header("Cache-Control", "no-cache")
		c.File(index)
	})
}
