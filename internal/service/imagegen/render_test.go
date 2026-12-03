package imagegen

import (
	"bytes"
	"image"
	"image/png"
	"testing"
)

func TestRenderUniqueAndSized(t *testing.T) {
	a, err := Render(Request{Title: "契约新娘大结局", SiteName: "Demo", Category: "短剧", Style: StyleDarkStream, Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	b, err := Render(Request{Title: "契约新娘大结局", SiteName: "Demo", Category: "短剧", Style: StyleDarkStream, Seed: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(a.PNG) < 1000 || len(b.PNG) < 1000 {
		t.Fatalf("png too small: %d %d", len(a.PNG), len(b.PNG))
	}
	if a.MD5 == b.MD5 {
		t.Fatal("different seeds must produce different MD5")
	}
	img, err := png.Decode(bytes.NewReader(a.PNG))
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds() != image.Rect(0, 0, Width, Height) {
		t.Fatalf("bounds = %v", img.Bounds())
	}
}

func TestStyleForTheme(t *testing.T) {
	if StyleForTheme("cinema-dark") != StyleDarkStream {
		t.Fatal(StyleForTheme("cinema-dark"))
	}
	if ResolveStyle("", "wiki-guide") != StyleComic {
		t.Fatal(ResolveStyle("", "wiki-guide"))
	}
}
