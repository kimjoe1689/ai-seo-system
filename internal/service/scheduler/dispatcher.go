package scheduler

import (
	"context"
	"errors"
	"log"
	"sync"
)

var (
	ErrDispatcherFull   = errors.New("webhook dispatcher queue is full")
	ErrDispatcherClosed = errors.New("webhook dispatcher is shut down")
)

// WebhookDispatcher runs webhook deliveries on a fixed pool of workers fed by
// a bounded buffer, so a burst of publishes cannot spawn unbounded goroutines
// and slow receivers never block the content workers.
type WebhookDispatcher struct {
	jobs   chan func(context.Context)
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu     sync.RWMutex // guards closed against concurrent Submit / Shutdown
	closed bool
}

func NewWebhookDispatcher(workers, buffer int) *WebhookDispatcher {
	if workers < 1 {
		workers = 1
	}
	ctx, cancel := context.WithCancel(context.Background())
	d := &WebhookDispatcher{jobs: make(chan func(context.Context), buffer), ctx: ctx, cancel: cancel}
	for i := 0; i < workers; i++ {
		d.wg.Add(1)
		go d.worker()
	}
	return d
}

func (d *WebhookDispatcher) worker() {
	defer d.wg.Done()
	for job := range d.jobs {
		d.run(job)
	}
}

func (d *WebhookDispatcher) run(job func(context.Context)) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[webhook] delivery panicked: %v", r)
		}
	}()
	job(d.ctx)
}

// Submit queues a delivery without blocking the caller.
func (d *WebhookDispatcher) Submit(job func(context.Context)) error {
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.closed {
		return ErrDispatcherClosed
	}
	select {
	case d.jobs <- job:
		return nil
	default:
		return ErrDispatcherFull
	}
}

// Shutdown stops accepting work and waits for queued and in-flight deliveries
// to finish. When ctx expires first, running deliveries are cancelled (their
// retries stop) and Shutdown returns ctx.Err() once the workers have exited.
func (d *WebhookDispatcher) Shutdown(ctx context.Context) error {
	d.mu.Lock()
	if !d.closed {
		d.closed = true
		close(d.jobs)
	}
	d.mu.Unlock()

	done := make(chan struct{})
	go func() {
		d.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		d.cancel()
		return nil
	case <-ctx.Done():
		d.cancel()
		<-done
		return ctx.Err()
	}
}
