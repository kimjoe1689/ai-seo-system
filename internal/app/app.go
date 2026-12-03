// Package app wires configuration, database, queue, services and HTTP routes
// together for the server and worker binaries.
package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/woo/ai-seo-system/internal/cache"
	"github.com/woo/ai-seo-system/internal/config"
	"github.com/woo/ai-seo-system/internal/handler/api"
	"github.com/woo/ai-seo-system/internal/handler/seo"
	"github.com/woo/ai-seo-system/internal/middleware"
	"github.com/woo/ai-seo-system/internal/repository"
	"github.com/woo/ai-seo-system/internal/service/scheduler"
	"github.com/woo/ai-seo-system/internal/service/seo_push"
)

type App struct {
	Cfg      *config.Config
	Repos    *repository.Repos
	Cache    *cache.Cache
	Svc      *scheduler.Service
	Queue    scheduler.Queue
	asynq    *scheduler.AsynqQueue
	Renderer *seo.Renderer
	BotLog   *middleware.BotLogger
	VisitLog *middleware.VisitLogger
}

// base builds everything shared by server and worker.
func base(cfg *config.Config) (*App, error) {
	db, err := repository.Open(cfg)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	repos := repository.New(db)
	c := cache.New()
	svc := scheduler.NewService(cfg, repos, c, seo_push.New())
	return &App{Cfg: cfg, Repos: repos, Cache: c, Svc: svc}, nil
}

// NewServer prepares the web + API + admin process.
func NewServer(cfg *config.Config) (*App, error) {
	a, err := base(cfg)
	if err != nil {
		return nil, err
	}
	if err := api.EnsureAdmin(cfg, a.Repos); err != nil {
		return nil, fmt.Errorf("ensure admin: %w", err)
	}
	if cfg.SeedDemoSite {
		if err := seedDemo(cfg, a.Repos); err != nil {
			log.Printf("[init] demo seed: %v", err)
		}
	}

	a.Renderer, err = seo.NewRenderer(cfg.TemplatesDir, cfg.DefaultTheme, cfg.TemplateReload)
	if err != nil {
		return nil, fmt.Errorf("load templates: %w", err)
	}

	if cfg.RedisAddr != "" {
		a.asynq = scheduler.NewAsynqQueue(cfg)
		a.Queue = a.asynq
		if cfg.EmbedWorker {
			if err := a.asynq.RunWorker(cfg, a.Svc); err != nil {
				return nil, fmt.Errorf("start asynq worker: %w", err)
			}
			log.Printf("[queue] Asynq worker started (redis %s, concurrency %d)", cfg.RedisAddr, cfg.WorkerConcurrency)
		}
	} else {
		// Zero-config mode: tasks run in-process; anything stuck in "generating"
		// from a previous run was lost with the old process.
		_ = a.Repos.Keywords.ResetStuck()
		a.Queue = scheduler.NewLocalQueue(cfg, a.Svc)
		log.Printf("[queue] REDIS_ADDR not set: using in-process queue")
	}
	a.Svc.SetQueue(a.Queue)

	a.BotLog = middleware.NewBotLogger(a.Repos.BotLogs)
	a.VisitLog = middleware.NewVisitLogger(a.Repos.VisitLogs)
	return a, nil
}

// Router builds the Gin engine.
func (a *App) Router() *gin.Engine {
	if a.Cfg.IsProd() {
		gin.SetMode(gin.ReleaseMode)
	}
	r := gin.New()
	// Only trust X-Forwarded-For from configured reverse proxies; otherwise a
	// client connecting directly could spoof its IP and bypass login limits.
	if err := r.SetTrustedProxies(a.Cfg.TrustedProxies); err != nil {
		log.Printf("[http] TRUSTED_PROXIES: %v", err)
	}
	r.Use(gin.Recovery())
	if !a.Cfg.IsProd() {
		r.Use(gin.Logger())
	}
	r.Use(middleware.CORS(a.Cfg.CORSOrigins))
	r.Use(middleware.SecurityHeaders())
	r.Use(middleware.SiteResolver(a.Repos, a.Cache)) // tenant routing by Host
	r.Use(a.BotLog.Middleware())                     // crawler analytics
	r.Use(a.VisitLog.Middleware())                   // human UV / IP estimates

	r.GET("/healthz", func(c *gin.Context) { c.String(http.StatusOK, "ok") })
	r.GET("/readyz", a.readyz)
	registerCoverAssets(r, a.Cfg.DataDir)

	api.New(a.Cfg, a.Repos, a.Cache, a.Svc, a.Renderer).Register(r)
	registerAdmin(r, a.Cfg.AdminDistDir)
	seo.New(a.Cfg, a.Repos, a.Cache, a.Renderer).Register(r)
	return r
}

// Run serves HTTP until SIGINT/SIGTERM, then shuts everything down gracefully.
func (a *App) Run() error {
	srv := &http.Server{
		Addr:              a.Cfg.Addr,
		Handler:           a.Router(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
		// No WriteTimeout: generate-social / publish API calls wait on the LLM for minutes.
	}
	errCh := make(chan error, 1)
	go func() {
		log.Printf("[http] listening on %s (env=%s, db=%s)", a.Cfg.Addr, a.Cfg.Env, a.Cfg.DBDriver)
		log.Printf("[http] admin console: http://localhost%s/admin/", a.Cfg.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	select {
	case err := <-errCh:
		return err
	case <-stop:
	}
	log.Println("[http] shutting down...")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	err := srv.Shutdown(ctx)
	if err != nil {
		log.Printf("[http] graceful shutdown: %v", err)
	}
	drainCtx, cancelDrain := context.WithTimeout(context.Background(), shutdownDrain)
	defer cancelDrain()
	a.Shutdown(drainCtx)
	return err
}

// shutdownDrain bounds how long background work (webhook retries, queued
// deliveries) may take after the HTTP server stopped. Keep it below the
// container stop grace period (docker-compose sets 45s).
const shutdownDrain = 30 * time.Second

// Shutdown stops the queue, drains webhook deliveries, flushes the crawler log
// and stops the cache janitor. HTTP handlers must have finished already.
func (a *App) Shutdown(ctx context.Context) {
	if a.Queue != nil {
		_ = a.Queue.Close()
	}
	if err := a.Svc.Close(ctx); err != nil {
		log.Printf("[shutdown] webhook deliveries cut short: %v", err)
	}
	if a.BotLog != nil {
		a.BotLog.Close()
	}
	if a.VisitLog != nil {
		a.VisitLog.Close()
	}
	a.Cache.Close()
	log.Println("[shutdown] done")
}

// RunWorker runs the standalone Asynq consumer (cmd/worker). Redis is required.
func RunWorker(cfg *config.Config) error {
	if cfg.RedisAddr == "" {
		return errors.New("REDIS_ADDR is required for the standalone worker")
	}
	a, err := base(cfg)
	if err != nil {
		return err
	}
	q := scheduler.NewAsynqQueue(cfg)
	a.Svc.SetQueue(q)
	if err := q.RunWorker(cfg, a.Svc); err != nil {
		return err
	}
	log.Printf("[worker] started (redis %s, concurrency %d)", cfg.RedisAddr, cfg.WorkerConcurrency)

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	log.Println("[worker] shutting down...")
	err = q.Close()
	ctx, cancel := context.WithTimeout(context.Background(), shutdownDrain)
	defer cancel()
	if cerr := a.Svc.Close(ctx); cerr != nil {
		log.Printf("[worker] webhook deliveries cut short: %v", cerr)
	}
	a.Cache.Close()
	return err
}
