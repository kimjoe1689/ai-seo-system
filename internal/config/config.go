// Package config loads runtime configuration from environment variables
// (optionally seeded from a local .env file).
package config

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Addr string // HTTP listen address, e.g. ":8080"
	Env  string // dev | prod

	DBDriver string // sqlite | postgres
	DBDSN    string // sqlite file path or postgres DSN

	RedisAddr     string // empty => in-process queue (zero-config dev mode)
	RedisPassword string
	RedisDB       int

	JWTSecret     string
	JWTExpire     time.Duration
	AdminUser     string
	AdminPassword string

	TemplatesDir   string
	AdminDistDir   string
	DataDir        string // uploads, local SQLite sibling; default "data"
	DefaultTheme   string
	TemplateReload bool // re-parse templates on every request (dev)

	PublicScheme string // auto | http | https
	EmbedWorker  bool   // run queue consumer inside the server process
	CORSOrigins  string // comma separated list, empty => disabled

	// TrustedProxies lists the addresses/CIDRs whose X-Forwarded-For header is
	// honoured when resolving the client IP (login rate limiting, crawler logs).
	TrustedProxies []string

	WorkerConcurrency int
	SchedulerEvery    time.Duration
	SeedDemoSite      bool
}

func Load() *Config {
	loadDotEnv(".env")

	c := &Config{
		Addr:     env("APP_ADDR", ":8080"),
		Env:      env("APP_ENV", "dev"),
		DBDriver: strings.ToLower(env("DB_DRIVER", "sqlite")),
		DBDSN:    env("DB_DSN", ""),

		RedisAddr:     env("REDIS_ADDR", ""),
		RedisPassword: env("REDIS_PASSWORD", ""),
		RedisDB:       envInt("REDIS_DB", 0),

		JWTSecret:     env("JWT_SECRET", defaultJWTSecret),
		JWTExpire:     time.Duration(envInt("JWT_EXPIRE_HOURS", 72)) * time.Hour,
		AdminUser:     env("ADMIN_USER", "admin"),
		AdminPassword: env("ADMIN_PASSWORD", defaultAdminPassword),

		TemplatesDir: env("TEMPLATES_DIR", "templates"),
		AdminDistDir: env("ADMIN_DIST_DIR", "web/dist"),
		DataDir:      env("DATA_DIR", "data"),
		DefaultTheme: env("DEFAULT_THEME", "default"),

		PublicScheme:   strings.ToLower(env("PUBLIC_SCHEME", "auto")),
		EmbedWorker:    envBool("EMBED_WORKER", true),
		CORSOrigins:    env("CORS_ORIGINS", ""),
		TrustedProxies: splitList(env("TRUSTED_PROXIES", defaultTrustedProxies)),

		WorkerConcurrency: envInt("WORKER_CONCURRENCY", 5),
		SchedulerEvery:    time.Duration(envInt("SCHEDULER_INTERVAL_MINUTES", 5)) * time.Minute,
		SeedDemoSite:      envBool("SEED_DEMO_SITE", true),
	}
	c.TemplateReload = envBool("TEMPLATE_RELOAD", c.Env != "prod")

	if c.DBDSN == "" {
		if c.DBDriver == "sqlite" {
			c.DBDSN = "data/app.db"
		} else {
			c.DBDSN = "host=localhost user=postgres password=postgres dbname=aiseo port=5432 sslmode=disable TimeZone=UTC"
		}
	}
	return c
}

func (c *Config) IsProd() bool { return c.Env == "prod" }

// Built-in placeholder values. Production refuses to start while any of them is still in use.
const (
	defaultJWTSecret      = "change-me-in-production"
	defaultAdminPassword  = "admin123456"
	minProdAdminPassword  = 12
	defaultTrustedProxies = "127.0.0.1,::1,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16,fc00::/7"
)

// Validate checks settings that must be safe before the server starts.
// Development mode accepts the placeholder defaults.
func (c *Config) Validate() error {
	for _, p := range c.TrustedProxies {
		if _, _, err := net.ParseCIDR(p); err != nil && net.ParseIP(p) == nil {
			return fmt.Errorf("TRUSTED_PROXIES: %q is not an IP or CIDR", p)
		}
	}
	if !c.IsProd() {
		return nil
	}
	if c.JWTSecret == defaultJWTSecret {
		return errors.New("refusing to start in prod with the default JWT_SECRET; set JWT_SECRET")
	}
	if c.AdminPassword == defaultAdminPassword {
		return errors.New("refusing to start in prod with the default ADMIN_PASSWORD; set ADMIN_PASSWORD")
	}
	if len(c.AdminPassword) < minProdAdminPassword {
		return fmt.Errorf("refusing to start in prod: ADMIN_PASSWORD must be at least %d characters", minProdAdminPassword)
	}
	if c.RedisAddr == "" {
		return errors.New("refusing to start in prod without REDIS_ADDR; in-process queue is not durable")
	}
	return nil
}

// splitList parses a comma separated list, dropping blanks.
func splitList(s string) []string {
	var out []string
	for _, v := range strings.Split(s, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func envBool(key string, def bool) bool {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			return b
		}
	}
	return def
}

// loadDotEnv is a tiny .env parser: KEY=VALUE per line, '#' comments,
// existing process environment always wins.
func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
			v = v[1 : len(v)-1] // quoted: keep verbatim (may contain " #")
		} else if i := strings.Index(v, " #"); i >= 0 {
			v = strings.TrimSpace(v[:i]) // strip inline comment
		}
		if _, exists := os.LookupEnv(k); !exists {
			_ = os.Setenv(k, v)
		}
	}
}

// SiteBaseURL returns scheme://domain used for canonical URLs, sitemaps and
// search engine pushes. PUBLIC_SCHEME=auto means https, except for local
// development domains which stay on http.
func (c *Config) SiteBaseURL(domain string) string {
	scheme := "https"
	switch {
	case c.PublicScheme == "http":
		scheme = "http"
	case c.PublicScheme == "auto" && IsLocalDomain(domain):
		scheme = "http"
	}
	return scheme + "://" + domain
}

// IsLocalDomain reports whether a domain is a local development host.
func IsLocalDomain(d string) bool {
	h := strings.Split(d, ":")[0]
	return h == "localhost" || h == "127.0.0.1" || h == "::1" || strings.HasSuffix(h, ".local") || strings.HasSuffix(h, ".test")
}
