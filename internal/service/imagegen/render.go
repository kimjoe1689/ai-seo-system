package imagegen

import (
	"bytes"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

const (
	Width  = 1200
	Height = 630
)

// Request describes one cover render.
type Request struct {
	Title    string
	SiteName string
	Category string
	Style    string
	Seed     int64 // diversifies noise / geometry; 0 => derive from title
}

// Result is the encoded PNG plus content hashes used for unique filenames.
type Result struct {
	PNG      []byte
	MD5      string
	FileHash string // short hash for the path segment
}

type palette struct {
	bg1, bg2, accent, badge, text color.RGBA
}

func paletteFor(style string) palette {
	switch NormalizeStyle(style) {
	case StyleDarkStream:
		return palette{rgb(12, 14, 22), rgb(36, 18, 48), rgb(232, 180, 74), rgb(180, 40, 50), rgb(245, 240, 230)}
	case StyleNeon:
		return palette{rgb(8, 8, 28), rgb(80, 20, 120), rgb(0, 255, 200), rgb(255, 40, 120), rgb(250, 250, 255)}
	case StyleMinimal:
		return palette{rgb(248, 245, 238), rgb(232, 224, 210), rgb(40, 40, 40), rgb(120, 90, 60), rgb(28, 28, 28)}
	case StyleComic:
		return palette{rgb(255, 248, 220), rgb(255, 210, 160), rgb(20, 20, 20), rgb(220, 40, 40), rgb(15, 15, 15)}
	case StyleWarm:
		return palette{rgb(255, 120, 60), rgb(180, 40, 80), rgb(255, 230, 180), rgb(40, 20, 20), rgb(255, 248, 240)}
	default: // tech
		return palette{rgb(6, 28, 48), rgb(10, 90, 90), rgb(80, 220, 200), rgb(30, 140, 200), rgb(240, 252, 255)}
	}
}

func rgb(r, g, b uint8) color.RGBA { return color.RGBA{R: r, G: g, B: b, A: 255} }

// Render builds a 1200x630 PNG cover. Pure Go — no CGO.
func Render(req Request) (*Result, error) {
	style := NormalizeStyle(req.Style)
	seed := req.Seed
	if seed == 0 {
		h := sha256.Sum256([]byte(req.Title + "|" + req.SiteName + "|" + style))
		seed = int64(h[0])<<56 | int64(h[1])<<48 | int64(h[2])<<40 | int64(h[3])<<32 |
			int64(h[4])<<24 | int64(h[5])<<16 | int64(h[6])<<8 | int64(h[7])
	}
	rng := rand.New(rand.NewSource(seed))
	pal := paletteFor(style)

	img := image.NewRGBA(image.Rect(0, 0, Width, Height))
	fillGradient(img, pal.bg1, pal.bg2, rng.Intn(4))
	drawDecor(img, style, pal, rng)
	drawBadge(img, firstNonEmpty(req.Category, req.SiteName, "SEO"), pal, face(28))
	drawTitle(img, req.Title, pal.text, face(54))
	if sn := strings.TrimSpace(req.SiteName); sn != "" {
		drawCornerMark(img, sn, pal.accent, face(22))
	}
	perturb(img, rng)

	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, img); err != nil {
		return nil, err
	}
	sum := md5.Sum(buf.Bytes())
	short := sha256.Sum256(buf.Bytes())
	return &Result{
		PNG:      buf.Bytes(),
		MD5:      hex.EncodeToString(sum[:]),
		FileHash: hex.EncodeToString(short[:8]),
	}, nil
}

func fillGradient(img *image.RGBA, a, b color.RGBA, mode int) {
	for y := 0; y < Height; y++ {
		for x := 0; x < Width; x++ {
			var t float64
			switch mode {
			case 1:
				t = float64(x) / float64(Width-1)
			case 2:
				t = float64(x+y) / float64(Width+Height-2)
			case 3:
				cx, cy := float64(Width)/2, float64(Height)/2
				dx, dy := float64(x)-cx, float64(y)-cy
				t = math.Min(1, math.Hypot(dx, dy)/(math.Hypot(cx, cy)))
			default:
				t = float64(y) / float64(Height-1)
			}
			img.SetRGBA(x, y, lerp(a, b, t))
		}
	}
}

func lerp(a, b color.RGBA, t float64) color.RGBA {
	return color.RGBA{
		R: uint8(float64(a.R)*(1-t) + float64(b.R)*t),
		G: uint8(float64(a.G)*(1-t) + float64(b.G)*t),
		B: uint8(float64(a.B)*(1-t) + float64(b.B)*t),
		A: 255,
	}
}

func drawDecor(img *image.RGBA, style string, pal palette, rng *rand.Rand) {
	switch style {
	case StyleComic:
		for y := 0; y < Height; y += 6 {
			for x := 0; x < Width; x += 6 {
				if (x/6+y/6)%2 == 0 {
					img.SetRGBA(x, y, color.RGBA{0, 0, 0, 30})
				}
			}
		}
	case StyleNeon:
		for i := 0; i < 8; i++ {
			x0, y0 := rng.Intn(Width), rng.Intn(Height)
			for d := 0; d < 400; d++ {
				x := (x0 + d) % Width
				y := (y0 + int(40*math.Sin(float64(d)/30))) % Height
				if y < 0 {
					y += Height
				}
				img.SetRGBA(x, y, color.RGBA{pal.accent.R, pal.accent.G, pal.accent.B, 90})
			}
		}
	default:
		for i := 0; i < 18; i++ {
			x0, y0 := rng.Intn(Width), rng.Intn(Height)
			w, h := 80+rng.Intn(220), 40+rng.Intn(140)
			c := pal.accent
			c.A = uint8(20 + rng.Intn(40))
			drawRect(img, x0, y0, w, h, c)
		}
	}
}

func drawRect(img *image.RGBA, x, y, w, h int, c color.RGBA) {
	for yy := y; yy < y+h && yy < Height; yy++ {
		if yy < 0 {
			continue
		}
		for xx := x; xx < x+w && xx < Width; xx++ {
			if xx < 0 {
				continue
			}
			base := img.RGBAAt(xx, yy)
			img.SetRGBA(xx, yy, blend(base, c))
		}
	}
}

func blend(a, b color.RGBA) color.RGBA {
	alpha := float64(b.A) / 255
	return color.RGBA{
		R: uint8(float64(a.R)*(1-alpha) + float64(b.R)*alpha),
		G: uint8(float64(a.G)*(1-alpha) + float64(b.G)*alpha),
		B: uint8(float64(a.B)*(1-alpha) + float64(b.B)*alpha),
		A: 255,
	}
}

func drawBadge(img *image.RGBA, text string, pal palette, face font.Face) {
	text = truncateRunes(text, 24)
	if text == "" || face == nil {
		return
	}
	padX, padY := 18, 10
	w := font.MeasureString(face, text).Ceil() + padX*2
	h := face.Metrics().Height.Ceil() + padY*2
	x0, y0 := 40, 40
	drawRect(img, x0, y0, w, h, pal.badge)
	drawString(img, face, text, x0+padX, y0+padY+face.Metrics().Ascent.Ceil(), color.White)
}

func drawCornerMark(img *image.RGBA, text string, c color.RGBA, face font.Face) {
	text = truncateRunes(text, 28)
	if face == nil {
		return
	}
	w := font.MeasureString(face, text).Ceil()
	drawString(img, face, text, Width-60-w, Height-40, c)
}

func drawTitle(img *image.RGBA, title string, c color.RGBA, face font.Face) {
	title = strings.TrimSpace(title)
	if title == "" || face == nil {
		return
	}
	lines := wrapText(face, title, Width-160, 4)
	lineH := face.Metrics().Height.Ceil() + 8
	totalH := lineH * len(lines)
	y := (Height-totalH)/2 + face.Metrics().Ascent.Ceil()
	for _, line := range lines {
		w := font.MeasureString(face, line).Ceil()
		x := (Width - w) / 2
		// soft shadow for readability on bright/dark backgrounds
		drawString(img, face, line, x+2, y+2, color.RGBA{0, 0, 0, 120})
		drawString(img, face, line, x, y, c)
		y += lineH
	}
}

func wrapText(face font.Face, text string, maxWidth, maxLines int) []string {
	words := splitUnits(text)
	var lines []string
	var cur string
	for _, w := range words {
		trial := cur + w
		if cur != "" && font.MeasureString(face, trial).Ceil() > maxWidth {
			lines = append(lines, cur)
			cur = strings.TrimLeft(w, " ")
			if len(lines) >= maxLines-1 {
				break
			}
			continue
		}
		cur = trial
	}
	if cur != "" && len(lines) < maxLines {
		lines = append(lines, cur)
	}
	if len(lines) == maxLines {
		last := lines[maxLines-1]
		for font.MeasureString(face, last+"…").Ceil() > maxWidth && len(last) > 1 {
			last = strings.TrimSpace(string([]rune(last)[:len([]rune(last))-1]))
		}
		lines[maxLines-1] = last + "…"
	}
	if len(lines) == 0 {
		return []string{truncateRunes(text, 40)}
	}
	return lines
}

// splitUnits keeps CJK characters as single units and groups Latin words.
func splitUnits(s string) []string {
	var out []string
	var buf strings.Builder
	flush := func() {
		if buf.Len() > 0 {
			out = append(out, buf.String())
			buf.Reset()
		}
	}
	for _, r := range s {
		if unicode.In(r, unicode.Han, unicode.Hangul, unicode.Hiragana, unicode.Katakana) {
			flush()
			out = append(out, string(r))
			continue
		}
		if unicode.IsSpace(r) {
			flush()
			out = append(out, " ")
			continue
		}
		buf.WriteRune(r)
	}
	flush()
	return out
}

func drawString(img *image.RGBA, face font.Face, s string, x, y int, c color.Color) {
	d := &font.Drawer{Dst: img, Src: image.NewUniform(c), Face: face, Dot: fixed.P(x, y)}
	d.DrawString(s)
}

func perturb(img *image.RGBA, rng *rand.Rand) {
	// Tiny pixel noise so MD5 / perceptual hashes differ even for similar titles.
	n := 800 + rng.Intn(400)
	for i := 0; i < n; i++ {
		x, y := rng.Intn(Width), rng.Intn(Height)
		p := img.RGBAAt(x, y)
		d := int(rng.Int31n(7)) - 3
		p.R = clamp(int(p.R) + d)
		p.G = clamp(int(p.G) + d)
		p.B = clamp(int(p.B) + d)
		img.SetRGBA(x, y, p)
	}
}

func clamp(v int) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}

func truncateRunes(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n])
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// ---- fonts ----

func face(size float64) font.Face {
	ft := loadFont()
	if ft == nil {
		return nil
	}
	f, err := opentype.NewFace(ft, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		return nil
	}
	return f
}

func loadFont() *opentype.Font {
	for _, p := range fontCandidates() {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		// TTC: try collection index 0
		// Skip TrueType collections here; prefer discrete .ttf/.otf files.
		if strings.HasSuffix(strings.ToLower(p), ".ttc") {
			continue
		}
		if f, err := opentype.Parse(b); err == nil {
			return f
		}
	}
	return nil
}

func fontCandidates() []string {
	var out []string
	win := os.Getenv("WINDIR")
	if win == "" {
		win = `C:\Windows`
	}
	for _, name := range []string{
		"msyh.ttc", "msyhbd.ttc", "simhei.ttf", "simsun.ttc", "msjh.ttc",
		"arialuni.ttf", "segoeui.ttf", "arial.ttf",
	} {
		out = append(out, filepath.Join(win, "Fonts", name))
	}
	out = append(out,
		"/usr/share/fonts/truetype/noto/NotoSansCJK-Regular.ttc",
		"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
		"/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf",
		"/usr/share/fonts/truetype/liberation/LiberationSans-Regular.ttf",
		"/System/Library/Fonts/PingFang.ttc",
		"/System/Library/Fonts/STHeiti Light.ttc",
	)
	if v := os.Getenv("AISEO_FONT_PATH"); v != "" {
		out = append([]string{v}, out...)
	}
	return out
}

// SaveCover writes PNG under dataDir/uploads/covers/<siteID>/ and returns the public URL path.
func SaveCover(dataDir string, siteID uint, slug, fileHash string, pngBytes []byte) (string, error) {
	if strings.TrimSpace(dataDir) == "" {
		dataDir = "data"
	}
	dir := filepath.Join(dataDir, "uploads", "covers", fmt.Sprintf("%d", siteID))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	safe := sanitizeFile(slug)
	name := fmt.Sprintf("%s-%s.png", safe, fileHash)
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, pngBytes, 0o644); err != nil {
		return "", err
	}
	return fmt.Sprintf("/assets/covers/%d/%s", siteID, name), nil
}

func sanitizeFile(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			b.WriteRune(r)
		} else if r == ' ' || r == '_' {
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		out = "cover"
	}
	if len(out) > 60 {
		out = out[:60]
	}
	return out
}
