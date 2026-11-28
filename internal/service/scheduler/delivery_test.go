package scheduler

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/woo/ai-seo-system/internal/model"
)

func samplePayload() WebhookPayload {
	site := &model.Site{Domain: "example.com", Name: "A & B <Drama>", TargetMarket: model.MarketGlobal}
	return BuildTestWebhookPayload(site, "https://example.com")
}

func fastSender(backoff ...time.Duration) *WebhookSender {
	return newWebhookSender(2*time.Second, backoff, WebhookConcurrency)
}

func TestWebhookSignature(t *testing.T) {
	type got struct {
		sig, event, delivery string
		body                 []byte
	}
	ch := make(chan got, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		ch <- got{r.Header.Get(HeaderWebhookSignature), r.Header.Get(HeaderWebhookEvent), r.Header.Get(HeaderWebhookDelivery), b}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"message":"Workflow was started"}`))
	}))
	defer srv.Close()

	p := samplePayload()
	res := fastSender().SendOnce(context.Background(), WebhookTarget{URL: srv.URL, Secret: "s3cret"}, p)
	if !res.OK || res.StatusCode != 200 || !res.Signed || res.Attempts != 1 || !strings.Contains(res.Response, "Workflow was started") {
		t.Fatalf("result = %+v", res)
	}
	r := <-ch
	mac := hmac.New(sha256.New, []byte("s3cret"))
	mac.Write(r.body)
	if want := "sha256=" + hex.EncodeToString(mac.Sum(nil)); r.sig != want {
		t.Errorf("signature = %q, want %q", r.sig, want)
	}
	if want, _ := EncodePayload(p); string(r.body) != string(want) {
		t.Error("sent body differs from EncodePayload")
	}
	if !strings.Contains(string(r.body), `"A & B <Drama>"`) {
		t.Errorf("HTML characters should not be escaped: %s", r.body)
	}
	if r.event != EventArticlePublished || r.delivery != res.DeliveryID || !strings.Contains(string(r.body), `"test":true`) {
		t.Errorf("headers/body: %q %q %s", r.event, r.delivery, r.body)
	}

	// No secret: no signature header.
	res = fastSender().SendOnce(context.Background(), WebhookTarget{URL: srv.URL}, p)
	if r := <-ch; r.sig != "" || res.Signed {
		t.Errorf("unsigned delivery carried signature %q", r.sig)
	}
}

func TestWebhookRetriesWithBackoff(t *testing.T) {
	var calls atomic.Int32
	var mu sync.Mutex
	ids := map[string]bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		ids[r.Header.Get(HeaderWebhookDelivery)] = true
		mu.Unlock()
		if calls.Add(1) <= 2 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()

	start := time.Now()
	res := fastSender(20*time.Millisecond, 40*time.Millisecond, 80*time.Millisecond).
		Send(context.Background(), WebhookTarget{URL: srv.URL}, samplePayload())
	if !res.OK || res.Attempts != 3 || res.StatusCode != http.StatusAccepted {
		t.Fatalf("result = %+v", res)
	}
	if el := time.Since(start); el < 60*time.Millisecond {
		t.Errorf("backoff not applied: finished in %v", el)
	}
	if len(ids) != 1 {
		t.Errorf("retries must reuse the delivery id, got %v", ids)
	}
}

func TestWebhookGivesUpAfterThreeRetries(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()
	res := fastSender(time.Millisecond, time.Millisecond, time.Millisecond).
		Send(context.Background(), WebhookTarget{URL: srv.URL}, samplePayload())
	if res.OK || res.Attempts != 4 || calls.Load() != 4 || res.StatusCode != 500 || res.Response != "boom" {
		t.Fatalf("result = %+v (calls %d)", res, calls.Load())
	}
	if s := res.Summary(); s != "4 attempt(s), HTTP 500 boom" {
		t.Errorf("summary = %q", s)
	}
}

func TestWebhookRetryPolicy(t *testing.T) {
	cases := []struct {
		status   int
		attempts int
	}{
		{http.StatusBadRequest, 1},      // receiver rejected the payload
		{http.StatusNotFound, 1},        // n8n workflow inactive / wrong path
		{http.StatusFound, 1},           // redirects are not followed
		{http.StatusTooManyRequests, 4}, // rate limited: retried
		{http.StatusBadGateway, 4},
	}
	for _, tc := range cases {
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			if tc.status == http.StatusFound {
				w.Header().Set("Location", "/elsewhere")
			}
			w.WriteHeader(tc.status)
		}))
		res := fastSender(time.Millisecond, time.Millisecond, time.Millisecond).
			Send(context.Background(), WebhookTarget{URL: srv.URL}, samplePayload())
		srv.Close()
		if res.OK || res.Attempts != tc.attempts || int(calls.Load()) != tc.attempts || res.StatusCode != tc.status {
			t.Errorf("HTTP %d: result = %+v, calls %d", tc.status, res, calls.Load())
		}
	}
}

func TestWebhookTimeoutIsRetried(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			select { // hang longer than the client timeout
			case <-time.After(2 * time.Second):
			case <-r.Context().Done():
			}
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	s := newWebhookSender(100*time.Millisecond, []time.Duration{time.Millisecond}, 4)
	res := s.Send(context.Background(), WebhookTarget{URL: srv.URL}, samplePayload())
	if !res.OK || res.Attempts != 2 {
		t.Fatalf("result = %+v", res)
	}
}

func TestWebhookCancelStopsRetries(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	res := fastSender(10*time.Second, 10*time.Second, 10*time.Second).Send(ctx, WebhookTarget{URL: srv.URL}, samplePayload())
	if res.OK || time.Since(start) > 2*time.Second || !strings.HasPrefix(res.Error, "gave up") {
		t.Fatalf("result = %+v after %v", res, time.Since(start))
	}
}

func TestWebhookConcurrencyLimit(t *testing.T) {
	const limit = 3
	var inFlight, peak atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := inFlight.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(30 * time.Millisecond)
		inFlight.Add(-1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	s := newWebhookSender(2*time.Second, nil, limit)
	var wg sync.WaitGroup
	var failed atomic.Int32
	for i := 0; i < 24; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if !s.Send(context.Background(), WebhookTarget{URL: srv.URL}, samplePayload()).OK {
				failed.Add(1)
			}
		}()
	}
	wg.Wait()
	if failed.Load() != 0 {
		t.Fatalf("%d deliveries failed", failed.Load())
	}
	if p := peak.Load(); p > limit || p < 2 {
		t.Errorf("peak concurrent requests = %d, want 2..%d", p, limit)
	}
}

func TestDispatcherBoundedQueueAndGracefulShutdown(t *testing.T) {
	d := NewWebhookDispatcher(2, 1)
	release := make(chan struct{})
	started := make(chan struct{}, 2)
	var done atomic.Int32
	blocking := func(ctx context.Context) {
		started <- struct{}{}
		<-release
		done.Add(1)
	}
	for i := 0; i < 2; i++ { // occupy both workers
		if err := d.Submit(blocking); err != nil {
			t.Fatal(err)
		}
		<-started
	}
	if err := d.Submit(func(context.Context) { done.Add(1) }); err != nil {
		t.Fatalf("buffered submit: %v", err)
	}
	if err := d.Submit(func(context.Context) {}); !errors.Is(err, ErrDispatcherFull) {
		t.Fatalf("submit on a full queue = %v, want ErrDispatcherFull", err)
	}

	shut := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		shut <- d.Shutdown(ctx)
	}()
	select {
	case err := <-shut:
		t.Fatalf("Shutdown returned before in-flight jobs finished: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	if err := d.Submit(func(context.Context) {}); !errors.Is(err, ErrDispatcherClosed) {
		t.Errorf("submit after shutdown = %v, want ErrDispatcherClosed", err)
	}
	close(release)
	if err := <-shut; err != nil {
		t.Fatalf("Shutdown = %v", err)
	}
	if done.Load() != 3 {
		t.Errorf("completed jobs = %d, want 3 (2 in flight + 1 queued)", done.Load())
	}
	if err := d.Shutdown(context.Background()); err != nil {
		t.Errorf("second Shutdown = %v", err)
	}
}

func TestDispatcherShutdownDeadlineCancelsDeliveries(t *testing.T) {
	d := NewWebhookDispatcher(1, 1)
	started := make(chan struct{})
	cancelled := make(chan struct{})
	_ = d.Submit(func(ctx context.Context) {
		close(started)
		<-ctx.Done()
		close(cancelled)
	})
	<-started
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := d.Shutdown(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Shutdown = %v, want deadline exceeded", err)
	}
	select {
	case <-cancelled:
	default:
		t.Fatal("in-flight delivery was not cancelled")
	}
}

func TestDispatcherSurvivesPanics(t *testing.T) {
	d := NewWebhookDispatcher(1, 4)
	ran := make(chan struct{})
	_ = d.Submit(func(context.Context) { panic("receiver exploded") })
	_ = d.Submit(func(context.Context) { close(ran) })
	select {
	case <-ran:
	case <-time.After(2 * time.Second):
		t.Fatal("worker died after a panic")
	}
	_ = d.Shutdown(context.Background())
}
