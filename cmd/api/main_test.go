package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// TC-001-16 (AC-001-11): liveness mengembalikan 200 selama proses hidup.
func TestTC001_16_HealthzReturns200(t *testing.T) {
	rec := httptest.NewRecorder()
	newRouter().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /healthz = %d, want 200", rec.Code)
	}
}

func TestHealthzRejectsOtherMethods(t *testing.T) {
	rec := httptest.NewRecorder()
	newRouter().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/healthz", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /healthz = %d, want 405", rec.Code)
	}
}

// startServer menjalankan run() di goroutine dan mengembalikan alamatnya setelah siap.
func startServer(t *testing.T, ctx context.Context, logs *bytes.Buffer) (string, <-chan error) {
	t.Helper()
	getenv := func(k string) string {
		return map[string]string{"HTTP_ADDR": "127.0.0.1:0", "SHUTDOWN_TIMEOUT": "2s"}[k]
	}
	ready := make(chan string, 1)
	done := make(chan error, 1)
	go func() { done <- run(ctx, getenv, logs, ready) }()
	select {
	case addr := <-ready:
		return addr, done
	case err := <-done:
		t.Fatalf("run() berhenti sebelum siap: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("run() tidak siap dalam 5 detik (constitution 10: startup ≤ 5 s)")
	}
	return "", nil
}

func TestRun_ServesAndShutsDownGracefully(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var logs bytes.Buffer
	addr, done := startServer(t, ctx, &logs)

	resp, err := http.Get("http://" + addr + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz: %v", err)
	}
	if err := resp.Body.Close(); err != nil {
		t.Fatalf("tutup body: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /healthz = %d, want 200", resp.StatusCode)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run() error saat shutdown = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("shutdown melebihi 5 detik")
	}
	if !bytes.Contains(logs.Bytes(), []byte(`"msg":"http request"`)) || !bytes.Contains(logs.Bytes(), []byte(`"http.route":"/healthz"`)) {
		t.Errorf("access log /healthz tidak ditemukan: %s", logs.String())
	}
	if !bytes.Contains(logs.Bytes(), []byte(`"msg":"server stopped"`)) {
		t.Errorf("log shutdown tidak ditemukan: %s", logs.String())
	}
}
