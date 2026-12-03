package app

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"
)

// registerCoverAssets serves generated covers from DATA_DIR/uploads/covers.
func registerCoverAssets(r *gin.Engine, dataDir string) {
	root := filepath.Join(dataDir, "uploads", "covers")
	r.GET("/assets/covers/*filepath", func(c *gin.Context) {
		rel := strings.TrimPrefix(filepath.ToSlash(filepath.Clean("/"+c.Param("filepath"))), "/")
		if rel == "" || strings.Contains(rel, "..") {
			c.Status(http.StatusNotFound)
			return
		}
		full := filepath.Join(root, filepath.FromSlash(rel))
		if !strings.HasPrefix(filepath.Clean(full), filepath.Clean(root)) {
			c.Status(http.StatusNotFound)
			return
		}
		if st, err := os.Stat(full); err != nil || st.IsDir() {
			c.Status(http.StatusNotFound)
			return
		}
		c.Header("Cache-Control", "public, max-age=31536000, immutable")
		c.File(full)
	})
}
