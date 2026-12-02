package app

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestReadyzWithoutRedis(t *testing.T) {
	_, c := newTestApp(t)
	w := c.do("GET", "/readyz", nil, "")
	if w.Code != http.StatusOK {
		t.Fatalf("readyz status %d: %s", w.Code, w.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["status"] != "ok" || body["db"] != "ok" || body["redis"] != "skipped" {
		t.Fatalf("readyz body = %#v", body)
	}
}

func TestHealthzIsAliveOnly(t *testing.T) {
	_, c := newTestApp(t)
	w := c.do("GET", "/healthz", nil, "")
	if w.Code != http.StatusOK || w.Body.String() != "ok" {
		t.Fatalf("healthz = %d %q", w.Code, w.Body.String())
	}
}
