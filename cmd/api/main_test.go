package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yswijaya0106/pilot-project/internal/platform/db/dbtest"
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
	dbURL := dbtest.URL(t)
	getenv := func(k string) string {
		return map[string]string{"HTTP_ADDR": "127.0.0.1:0", "SHUTDOWN_TIMEOUT": "2s", "DATABASE_URL": dbURL, "FAKEPAY_WEBHOOK_SECRET": testWebhookSecret}[k]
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

// get membaca body sampai habis lalu menutupnya, agar koneksi keep-alive dipakai ulang dan tidak ada koneksi
// "baru tanpa request" yang menahan Shutdown sampai 5 detik (perilaku net/http; penyebab test flaky 3/30).
func get(t *testing.T, c *http.Client, url string) int {
	t.Helper()
	resp, err := c.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	if _, err := io.Copy(io.Discard, resp.Body); err != nil {
		t.Fatalf("baca body %s: %v", url, err)
	}
	if err := resp.Body.Close(); err != nil {
		t.Fatalf("tutup body %s: %v", url, err)
	}
	return resp.StatusCode
}

func TestRun_ServesAndShutsDownGracefully(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var logs bytes.Buffer
	addr, done := startServer(t, ctx, &logs)
	client := &http.Client{Timeout: 2 * time.Second}

	if code := get(t, client, "http://"+addr+"/healthz"); code != http.StatusOK {
		t.Fatalf("GET /healthz = %d, want 200", code)
	}
	if code := get(t, client, "http://"+addr+"/readyz"); code != http.StatusOK {
		t.Fatalf("GET /readyz = %d, want 200", code)
	}
	if code := get(t, client, "http://"+addr+"/v1/products"); code != http.StatusOK {
		t.Fatalf("GET /v1/products = %d, want 200 (rute katalog terpasang)", code)
	}
	// Rute webhook terpasang dengan verifikasi tanda tangan (tanpa header → 401).
	resp, err := client.Post("http://"+addr+"/v1/webhooks/fakepay", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("POST /v1/webhooks/fakepay tanpa tanda tangan = %d, want 401", resp.StatusCode)
	}
	client.CloseIdleConnections()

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

func TestRun_FailsFastWithoutUsableDatabase(t *testing.T) {
	cases := map[string]string{
		"tanpa DATABASE_URL":      "",
		"database tidak tersedia": "postgres://pilot@127.0.0.1:1/tidak_ada?sslmode=disable&connect_timeout=1",
	}
	for name, url := range cases {
		t.Run(name, func(t *testing.T) {
			getenv := func(k string) string {
				return map[string]string{"HTTP_ADDR": "127.0.0.1:0", "DATABASE_URL": url, "FAKEPAY_WEBHOOK_SECRET": testWebhookSecret}[k]
			}
			done := make(chan error, 1)
			go func() { done <- run(context.Background(), getenv, io.Discard, nil) }()
			select {
			case err := <-done:
				if err == nil {
					t.Fatal("run() error = nil, want error")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("run() tidak gagal cepat (≤ 5 s) tanpa database")
			}
		})
	}
}

// testWebhookSecret sintetis (repo publik).
const testWebhookSecret = "rahasia-main-uji-sintetis-0123456789ab"

// TC-003-26: layanan tidak start tanpa rahasia webhook; pesan tidak memuat nilai rahasia.
func TestTC003_26_RunFailsWithoutWebhookSecret(t *testing.T) {
	for name, secret := range map[string]string{"kosong": "", "pendek": "rahasia-pendek-sintetis"} {
		getenv := func(k string) string {
			return map[string]string{"HTTP_ADDR": "127.0.0.1:0", "DATABASE_URL": "postgres://u@127.0.0.1:1/x", "FAKEPAY_WEBHOOK_SECRET": secret}[k]
		}
		err := run(context.Background(), getenv, io.Discard, nil)
		if err == nil || !strings.Contains(err.Error(), "FAKEPAY_WEBHOOK_SECRET") || (secret != "" && strings.Contains(err.Error(), secret)) {
			t.Errorf("%s: run() error = %v", name, err)
		}
	}
}
