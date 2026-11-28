// Command server runs the web (multi-tenant SSR sites) + REST API + admin
// console in one process. By default it also embeds the queue worker.
package main

import (
	"log"

	"github.com/woo/ai-seo-system/internal/app"
	"github.com/woo/ai-seo-system/internal/config"
)

func main() {
	log.SetFlags(log.LstdFlags | log.Lshortfile)
	cfg := config.Load()
	if cfg.IsProd() && cfg.JWTSecret == "change-me-in-production" {
		log.Fatal("refusing to start in prod with the default JWT_SECRET; set JWT_SECRET")
	}
	a, err := app.NewServer(cfg)
	if err != nil {
		log.Fatalf("init: %v", err)
	}
	if err := a.Run(); err != nil {
		log.Fatalf("server: %v", err)
	}
}
