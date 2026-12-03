package imagegen

import "strings"

// Procedural cover styles. Sites can pin ImageStyle; otherwise ThemeName maps here.
const (
	StyleDarkStream = "dark_stream" // cinema-dark
	StyleNeon       = "neon"        // portal-grid
	StyleMinimal    = "minimal"     // editorial-minimal
	StyleComic      = "comic"       // wiki-guide / comic hubs
	StyleTech       = "tech"        // default
	StyleWarm       = "warm"        // magazine
)

var allStyles = []string{StyleDarkStream, StyleNeon, StyleMinimal, StyleComic, StyleTech, StyleWarm}

// StyleForTheme picks a default cover style from a front-end theme name.
func StyleForTheme(theme string) string {
	switch strings.ToLower(strings.TrimSpace(theme)) {
	case "cinema-dark":
		return StyleDarkStream
	case "portal-grid":
		return StyleNeon
	case "editorial-minimal":
		return StyleMinimal
	case "wiki-guide":
		return StyleComic
	case "magazine":
		return StyleWarm
	default:
		return StyleTech
	}
}

// NormalizeStyle returns a known style or falls back to StyleTech.
func NormalizeStyle(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	for _, k := range allStyles {
		if s == k {
			return k
		}
	}
	return StyleTech
}

// ResolveStyle prefers an explicit site style, else the theme mapping.
func ResolveStyle(imageStyle, themeName string) string {
	if strings.TrimSpace(imageStyle) != "" {
		return NormalizeStyle(imageStyle)
	}
	return StyleForTheme(themeName)
}

// Styles returns the built-in style ids for the admin console.
func Styles() []string { return append([]string(nil), allStyles...) }
