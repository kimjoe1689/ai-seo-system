package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadDotEnv(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".env")
	content := "# comment\nT_PLAIN=value   # inline comment\nT_QUOTED=\"a # b\"\nT_EMPTY=\nT_PRESET=fromfile\n"
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("T_PRESET", "fromenv")
	loadDotEnv(p)
	defer func() { os.Unsetenv("T_PLAIN"); os.Unsetenv("T_QUOTED"); os.Unsetenv("T_EMPTY") }()

	if got := os.Getenv("T_PLAIN"); got != "value" {
		t.Errorf("T_PLAIN = %q", got)
	}
	if got := os.Getenv("T_QUOTED"); got != "a # b" {
		t.Errorf("T_QUOTED = %q", got)
	}
	if got := os.Getenv("T_PRESET"); got != "fromenv" {
		t.Errorf("process env must win, got %q", got)
	}
}

func TestSiteBaseURL(t *testing.T) {
	c := &Config{PublicScheme: "auto"}
	if got := c.SiteBaseURL("example.com"); got != "https://example.com" {
		t.Error(got)
	}
	if got := c.SiteBaseURL("localhost"); got != "http://localhost" {
		t.Error(got)
	}
	c.PublicScheme = "http"
	if got := c.SiteBaseURL("example.com"); got != "http://example.com" {
		t.Error(got)
	}
}
