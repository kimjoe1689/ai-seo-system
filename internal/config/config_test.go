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

func TestValidateProdRefusesPlaceholders(t *testing.T) {
	strong := "a-long-enough-admin-password"
	cases := []struct {
		name    string
		cfg     Config
		wantErr bool
	}{
		{"dev accepts defaults", Config{Env: "dev", JWTSecret: defaultJWTSecret, AdminPassword: defaultAdminPassword}, false},
		{"prod default JWT", Config{Env: "prod", JWTSecret: defaultJWTSecret, AdminPassword: strong}, true},
		{"prod default admin password", Config{Env: "prod", JWTSecret: "s", AdminPassword: defaultAdminPassword}, true},
		{"prod short admin password", Config{Env: "prod", JWTSecret: "s", AdminPassword: "short-1", RedisAddr: "redis:6379"}, true},
		{"prod missing redis", Config{Env: "prod", JWTSecret: "s", AdminPassword: strong}, true},
		{"prod ok", Config{Env: "prod", JWTSecret: "s", AdminPassword: strong, RedisAddr: "redis:6379"}, false},
		{"bad trusted proxy", Config{Env: "dev", TrustedProxies: []string{"not-an-ip"}}, true},
		{"trusted proxy CIDR ok", Config{Env: "dev", TrustedProxies: []string{"10.0.0.0/8", "::1"}}, false},
	}
	for _, c := range cases {
		err := c.cfg.Validate()
		if (err != nil) != c.wantErr {
			t.Errorf("%s: err = %v, wantErr %v", c.name, err, c.wantErr)
		}
	}
}

func TestSplitList(t *testing.T) {
	got := splitList(" 10.0.0.0/8, ,::1,")
	if len(got) != 2 || got[0] != "10.0.0.0/8" || got[1] != "::1" {
		t.Errorf("splitList = %q", got)
	}
}
