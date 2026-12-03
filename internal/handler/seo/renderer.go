// Package seo implements the public, server-side rendered tenant websites
// plus sitemap.xml / robots.txt.
package seo

import (
	"fmt"
	"html/template"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Every theme directory must provide base.html and these page templates.
var pageNames = []string{"index", "category", "tag", "topic", "article", "notfound"}

const sharedDir = "_shared"

var funcMap = template.FuncMap{
	"date":     func(t time.Time) string { return t.Format("2006-01-02") },
	"dateLong": func(t time.Time) string { return t.Format("Jan 2, 2006") },
	"iso":      func(t time.Time) string { return t.Format(time.RFC3339) },
	"add":      func(a, b int) int { return a + b },
	"sub":      func(a, b int) int { return a - b },
	"join":     strings.Join,
	"hue":      hue,
	"initial":  initial,
	// raw outputs admin-provided markup verbatim (Site.CustomHeadCode only).
	"raw": func(s string) template.HTML { return template.HTML(s) },
	"seq": func(from, to int) []int {
		var out []int
		for i := from; i <= to; i++ {
			out = append(out, i)
		}
		return out
	},
}

type theme map[string]*template.Template

// Renderer loads html/template themes from <templates>/<theme>/ and renders
// pages for the theme chosen by each site. Unknown themes fall back to the
// default theme.
type Renderer struct {
	dir          string
	defaultTheme string
	reload       bool

	mu     sync.RWMutex
	themes map[string]theme
}

func NewRenderer(dir, defaultTheme string, reload bool) (*Renderer, error) {
	r := &Renderer{dir: dir, defaultTheme: defaultTheme, reload: reload, themes: map[string]theme{}}
	names, err := r.ThemeNames()
	if err != nil {
		return nil, err
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("no themes found in %s", dir)
	}
	for _, n := range names {
		t, err := r.loadTheme(n)
		if err != nil {
			return nil, fmt.Errorf("theme %q: %w", n, err)
		}
		r.themes[n] = t
	}
	if _, ok := r.themes[defaultTheme]; !ok {
		return nil, fmt.Errorf("default theme %q not found in %s", defaultTheme, dir)
	}
	return r, nil
}

// ThemeNames lists the valid theme directories (those containing base.html).
func (r *Renderer) ThemeNames() ([]string, error) {
	entries, err := os.ReadDir(r.dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(r.dir, e.Name(), "base.html")); err == nil {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out, nil
}

func (r *Renderer) loadTheme(name string) (theme, error) {
	root := filepath.Join(r.dir, name)
	// <templates>/_shared/*.html (SEO head, tracking) is parsed into every theme;
	// it has no base.html, so it is never listed as a theme itself.
	shared, _ := filepath.Glob(filepath.Join(r.dir, sharedDir, "*.html"))
	partials, _ := filepath.Glob(filepath.Join(root, "partials", "*.html"))
	partials = append(shared, partials...)
	t := theme{}
	for _, page := range pageNames {
		files := append([]string{filepath.Join(root, "base.html")}, partials...)
		files = append(files, filepath.Join(root, page+".html"))
		tpl, err := template.New(page).Funcs(funcMap).ParseFiles(files...)
		if err != nil {
			return nil, err
		}
		t[page] = tpl
	}
	return t, nil
}

func (r *Renderer) get(themeName, page string) (*template.Template, error) {
	if r.reload {
		for _, n := range []string{themeName, r.defaultTheme} {
			if n == "" {
				continue
			}
			if t, err := r.loadTheme(n); err == nil {
				return t[page], nil
			} else if n == r.defaultTheme {
				return nil, err
			}
		}
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	t, ok := r.themes[themeName]
	if !ok {
		t = r.themes[r.defaultTheme]
	}
	tpl, ok := t[page]
	if !ok {
		return nil, fmt.Errorf("template %q missing", page)
	}
	return tpl, nil
}

// Render executes <theme>/<page>.html wrapped by base.html.
func (r *Renderer) Render(w io.Writer, themeName, page string, data any) error {
	tpl, err := r.get(themeName, page)
	if err != nil {
		return err
	}
	return tpl.ExecuteTemplate(w, "base.html", data)
}
