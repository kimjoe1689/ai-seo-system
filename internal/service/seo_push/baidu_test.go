package seo_push

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/woo/ai-seo-system/internal/model"
)

func TestParseBaiduResponse(t *testing.T) {
	got, ok := ParseBaiduResponse(`{"remain":10,"success":2,"not_same_site":0,"not_valid":0}`)
	if !ok || got.Remain != 10 || got.Success != 2 {
		t.Fatalf("got %#v ok=%v", got, ok)
	}
	got, ok = ParseBaiduResponse(`HTTP 200 {"remain":0,"success":1}`)
	if !ok || got.Remain != 0 || got.Success != 1 {
		t.Fatalf("prefixed body %#v ok=%v", got, ok)
	}
	if _, ok := ParseBaiduResponse("not json"); ok {
		t.Fatal("expected parse failure")
	}
}

func TestBaiduQuotaPause(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		body, _ := io.ReadAll(r.Body)
		_ = body
		if hits == 1 {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"remain":0,"success":1}`))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"remain":99,"success":1}`))
	}))
	defer srv.Close()

	p := New()
	p.BaiduEndpoint = srv.URL
	site := &model.Site{ID: 7, Domain: "example.com", BaiduToken: "tok", PushBaidu: true}

	r1 := p.Baidu(context.Background(), site, []string{"https://example.com/a"})
	if !r1.Success || !strings.Contains(r1.Response, "remain=0") {
		t.Fatalf("first push: %#v", r1)
	}
	if p.BaiduRemain(7) != 0 {
		t.Fatalf("remain = %d", p.BaiduRemain(7))
	}

	r2 := p.Baidu(context.Background(), site, []string{"https://example.com/b"})
	if r2.Success || !strings.Contains(r2.Response, "quota exhausted") {
		t.Fatalf("expected pause, got %#v", r2)
	}
	if hits != 1 {
		t.Fatalf("second push should not hit network, hits=%d", hits)
	}
}
