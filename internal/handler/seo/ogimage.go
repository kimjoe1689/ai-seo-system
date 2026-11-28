package seo

import (
	"bytes"
	"image"
	"image/png"
	"math"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/woo/ai-seo-system/internal/cache"
	"github.com/woo/ai-seo-system/internal/middleware"
)

// ogDefaultPath is the generated share card used when a page has no cover
// image, so og:image / twitter:image (summary_large_image) are always set.
const ogDefaultPath = "/og-default.png"

const (
	ogWidth  = 1200
	ogHeight = 630
)

func (h *Handler) OGDefaultImage(c *gin.Context) {
	site := middleware.GetSite(c)
	key := cache.SitePrefix(site.ID) + "og-default"
	c.Header("Cache-Control", "public, max-age=86400")
	if v, ok := h.cache.Get(key); ok {
		c.Data(http.StatusOK, "image/png", v.([]byte))
		return
	}
	b, err := ogCard(hue(site.Domain))
	if err != nil {
		h.serverError(c, err)
		return
	}
	h.cache.Set(key, b, 24*time.Hour)
	c.Data(http.StatusOK, "image/png", b)
}

// ogCard renders a 1200x630 diagonal gradient with a soft highlight in the
// site's colour (stable per domain).
func ogCard(h int) ([]byte, error) {
	img := image.NewRGBA(image.Rect(0, 0, ogWidth, ogHeight))
	r1, g1, b1 := hslToRGB(float64(h), 0.65, 0.34)
	r2, g2, b2 := hslToRGB(float64((h+40)%360), 0.70, 0.10)
	cx, cy, radius := float64(ogWidth)*0.78, float64(ogHeight)*0.28, 420.0
	for y := 0; y < ogHeight; y++ {
		for x := 0; x < ogWidth; x++ {
			t := float64(x+y) / float64(ogWidth+ogHeight)
			r, g, b := lerp(r1, r2, t), lerp(g1, g2, t), lerp(b1, b2, t)
			if d := math.Hypot(float64(x)-cx, float64(y)-cy); d < radius {
				glow := 0.18 * (1 - d/radius)
				r, g, b = r+(255-r)*glow, g+(255-g)*glow, b+(255-b)*glow
			}
			i := img.PixOffset(x, y)
			img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = uint8(r), uint8(g), uint8(b), 255
		}
	}
	var buf bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func lerp(a, b, t float64) float64 { return a + (b-a)*t }

func hslToRGB(h, s, l float64) (float64, float64, float64) {
	c := (1 - math.Abs(2*l-1)) * s
	x := c * (1 - math.Abs(math.Mod(h/60, 2)-1))
	m := l - c/2
	var r, g, b float64
	switch {
	case h < 60:
		r, g, b = c, x, 0
	case h < 120:
		r, g, b = x, c, 0
	case h < 180:
		r, g, b = 0, c, x
	case h < 240:
		r, g, b = 0, x, c
	case h < 300:
		r, g, b = x, 0, c
	default:
		r, g, b = c, 0, x
	}
	return (r + m) * 255, (g + m) * 255, (b + m) * 255
}
