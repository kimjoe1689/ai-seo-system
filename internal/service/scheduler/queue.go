package scheduler

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/url"
	"runtime/debug"
	"sync"
	"time"

	"github.com/hibiken/asynq"

	"github.com/woo/ai-seo-system/internal/config"
)

func urlEscape(s string) string { return url.QueryEscape(s) }

// ======================= Asynq (Redis) =======================

type AsynqQueue struct {
	client    *asynq.Client
	redisOpt  asynq.RedisClientOpt
	server    *asynq.Server
	scheduler *asynq.Scheduler
}

func NewAsynqQueue(cfg *config.Config) *AsynqQueue {
	opt := asynq.RedisClientOpt{Addr: cfg.RedisAddr, Password: cfg.RedisPassword, DB: cfg.RedisDB}
	return &AsynqQueue{client: asynq.NewClient(opt), redisOpt: opt}
}

func (q *AsynqQueue) EnqueueGenerate(ctx context.Context, p GeneratePayload) error {
	b, _ := json.Marshal(p)
	_, err := q.client.EnqueueContext(ctx, asynq.NewTask(TypeGenerate, b),
		asynq.MaxRetry(1), asynq.Timeout(12*time.Minute), asynq.Queue("default"))
	return err
}

func (q *AsynqQueue) EnqueuePush(ctx context.Context, p PushPayload) error {
	b, _ := json.Marshal(p)
	_, err := q.client.EnqueueContext(ctx, asynq.NewTask(TypePush, b),
		asynq.MaxRetry(3), asynq.Timeout(3*time.Minute), asynq.Queue("default"))
	return err
}

func (q *AsynqQueue) EnqueueSocial(ctx context.Context, p SocialPayload) error {
	b, _ := json.Marshal(p)
	_, err := q.client.EnqueueContext(ctx, asynq.NewTask(TypeSocial, b),
		asynq.MaxRetry(1), asynq.Timeout(6*time.Minute), asynq.Queue("default"))
	return err
}

func (q *AsynqQueue) EnqueueWebhook(ctx context.Context, p WebhookTask) error {
	b, _ := json.Marshal(p)
	// WebhookSender retries internally (2s/5s/15s); Asynq only re-runs on crashes.
	_, err := q.client.EnqueueContext(ctx, asynq.NewTask(TypeWebhook, b),
		asynq.MaxRetry(0), asynq.Timeout(3*time.Minute), asynq.Queue("default"))
	return err
}

// RunWorker starts the Asynq consumer plus the periodic scheduler tick.
// It returns immediately; call Close to stop both.
func (q *AsynqQueue) RunWorker(cfg *config.Config, svc *Service) error {
	q.server = asynq.NewServer(q.redisOpt, asynq.Config{
		Concurrency: cfg.WorkerConcurrency,
		Queues:      map[string]int{"default": 1},
		// Let in-flight tasks (e.g. a webhook in its retry backoff) finish on
		// SIGTERM; unfinished ones are re-queued by Asynq.
		ShutdownTimeout: 30 * time.Second,
	})
	mux := asynq.NewServeMux()
	mux.HandleFunc(TypeGenerate, func(ctx context.Context, t *asynq.Task) error {
		var p GeneratePayload
		if err := json.Unmarshal(t.Payload(), &p); err != nil {
			return err
		}
		return svc.HandleGenerate(ctx, p)
	})
	mux.HandleFunc(TypePush, func(ctx context.Context, t *asynq.Task) error {
		var p PushPayload
		if err := json.Unmarshal(t.Payload(), &p); err != nil {
			return err
		}
		return svc.HandlePush(ctx, p)
	})
	mux.HandleFunc(TypeSocial, func(ctx context.Context, t *asynq.Task) error {
		var p SocialPayload
		if err := json.Unmarshal(t.Payload(), &p); err != nil {
			return err
		}
		return svc.HandleSocial(ctx, p)
	})
	mux.HandleFunc(TypeWebhook, func(ctx context.Context, t *asynq.Task) error {
		var p WebhookTask
		if err := json.Unmarshal(t.Payload(), &p); err != nil {
			return err
		}
		return svc.HandleWebhook(ctx, p)
	})
	mux.HandleFunc(TypeTick, func(ctx context.Context, _ *asynq.Task) error {
		return svc.HandleTick(ctx)
	})
	if err := q.server.Start(mux); err != nil {
		return err
	}

	q.scheduler = asynq.NewScheduler(q.redisOpt, &asynq.SchedulerOpts{Location: time.Local})
	spec := "@every " + cfg.SchedulerEvery.String()
	if _, err := q.scheduler.Register(spec, asynq.NewTask(TypeTick, nil),
		asynq.Unique(cfg.SchedulerEvery/2), asynq.MaxRetry(0), asynq.Queue("default")); err != nil {
		return err
	}
	return q.scheduler.Start()
}

func (q *AsynqQueue) Close() error {
	if q.scheduler != nil {
		q.scheduler.Shutdown()
	}
	if q.server != nil {
		q.server.Shutdown()
	}
	return q.client.Close()
}

// ======================= Local (zero-config dev) =======================

// LocalQueue is an in-process replacement for Asynq used when no Redis is
// configured. Tasks are lost on restart (stuck keywords are reset at boot).
type LocalQueue struct {
	svc    *Service
	jobs   chan func(context.Context)
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func NewLocalQueue(cfg *config.Config, svc *Service) *LocalQueue {
	ctx, cancel := context.WithCancel(context.Background())
	q := &LocalQueue{svc: svc, jobs: make(chan func(context.Context), 10000), cancel: cancel}

	workers := cfg.WorkerConcurrency
	if workers < 1 {
		workers = 1
	}
	for i := 0; i < workers; i++ {
		q.wg.Add(1)
		go func() {
			defer q.wg.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case job := <-q.jobs:
					runJob(ctx, job)
				}
			}
		}()
	}

	// cron tick
	q.wg.Add(1)
	go func() {
		defer q.wg.Done()
		timer := time.NewTimer(15 * time.Second) // first tick shortly after boot
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				runJob(ctx, func(ctx context.Context) {
					if err := svc.HandleTick(ctx); err != nil {
						log.Printf("[tick] %v", err)
					}
				})
				timer.Reset(cfg.SchedulerEvery)
			}
		}
	}()
	return q
}

// runJob keeps a panicking task from taking the worker (and the process) down.
func runJob(ctx context.Context, job func(context.Context)) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[queue] task panicked: %v\n%s", r, debug.Stack())
		}
	}()
	job(ctx)
}

func (q *LocalQueue) submit(fn func(context.Context)) error {
	select {
	case q.jobs <- fn:
		return nil
	default:
		return errors.New("local queue is full")
	}
}

func (q *LocalQueue) EnqueueGenerate(_ context.Context, p GeneratePayload) error {
	return q.submit(func(ctx context.Context) {
		if err := q.svc.HandleGenerate(ctx, p); err != nil {
			log.Printf("[generate] %v", err)
		}
	})
}

func (q *LocalQueue) EnqueuePush(_ context.Context, p PushPayload) error {
	return q.submit(func(ctx context.Context) {
		if err := q.svc.HandlePush(ctx, p); err != nil {
			log.Printf("[push] %v", err)
		}
	})
}

func (q *LocalQueue) EnqueueSocial(_ context.Context, p SocialPayload) error {
	return q.submit(func(ctx context.Context) {
		_ = q.svc.HandleSocial(ctx, p) // failures are logged by the handler
	})
}

// EnqueueWebhook uses the dedicated webhook pool so slow receivers (with up to
// three backoff retries) never occupy the generation workers.
func (q *LocalQueue) EnqueueWebhook(_ context.Context, p WebhookTask) error {
	return q.svc.Dispatcher.Submit(func(ctx context.Context) {
		_ = q.svc.HandleWebhook(ctx, p)
	})
}

func (q *LocalQueue) Close() error {
	q.cancel()
	q.wg.Wait()
	return nil
}
