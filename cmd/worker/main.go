// Command worker is a standalone Asynq consumer (AI generation, search engine
// pushes and the publish scheduler). It needs REDIS_ADDR. Run it only when you
// start the server with EMBED_WORKER=false.
package main

import (
	"log"

	"github.com/woo/ai-seo-system/internal/app"
	"github.com/woo/ai-seo-system/internal/config"
)

func main() {
	log.SetFlags(log.LstdFlags | log.Lshortfile)
	if err := app.RunWorker(config.Load()); err != nil {
		log.Fatalf("worker: %v", err)
	}
}
