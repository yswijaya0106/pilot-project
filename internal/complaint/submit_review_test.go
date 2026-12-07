package complaint_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/yswijaya0106/pilot-project/internal/complaint"
	"github.com/yswijaya0106/pilot-project/internal/platform/httpx"
	"github.com/yswijaya0106/pilot-project/internal/platform/logging"
)

// Review security T2 (004): reproduksi B1, P1, P2, P3, S1, S2.

// B1: hash idempotency dihitung dari teks yang SUDAH disamarkan, bukan teks asli (hash tanpa kunci atas nomor kartu
// bisa dibalik dengan menebak sisa digit).
func TestReviewB1_HashUsesMaskedText(t *testing.T) {
	e := newEnv(t)
	p := e.placeOrder(t, "P-1")
	raw := "kartu 4111 1111 1111 1111 terdebet dua kali"
	if r := e.submit(p, "cmp-hash-0001", raw); r.Code != 202 {
		t.Fatalf("%d %s", r.Code, r.Body.String())
	}
	var stored []byte
	if err := e.pool.QueryRow(context.Background(), "SELECT request_hash FROM idempotency_keys WHERE key = 'cmp-hash-0001'").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	rawHash := sha256.Sum256([]byte("complaint.create\x00" + p.OrderID + "\x00" + raw))
	maskedHash := sha256.Sum256([]byte("complaint.create\x00" + p.OrderID + "\x00" + complaint.MaskStored(raw)))
	if bytes.Equal(stored, rawHash[:]) || !bytes.Equal(stored, maskedHash[:]) {
		t.Fatal("request_hash dihitung dari teks asli (nomor kartu bisa dipulihkan)")
	}
}

// P1 + S1: order dipegang FOR UPDATE (seperti job kedaluwarsa) > lock_timeout → 503 cepat dengan Retry-After, tanpa
// baris keluhan/key; diulang dengan key sama setelah kunci lepas → 202.
func TestReviewP1_LockTimeoutIs503(t *testing.T) {
	e := newEnv(t)
	p := e.placeOrder(t, "P-1")
	ctx := context.Background()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "SELECT 1 FROM orders WHERE id = $1 FOR UPDATE", p.OrderID); err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	rec := e.submit(p, "cmp-lock-0001", msg)
	elapsed := time.Since(began)
	_ = tx.Rollback(ctx)
	if rec.Code != http.StatusServiceUnavailable || errCode(t, rec) != "UNAVAILABLE" || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("saat terkunci: %d %s %v", rec.Code, rec.Body.String(), rec.Header())
	}
	if elapsed >= 900*time.Millisecond {
		t.Fatalf("menunggu %v: lock_timeout 500 ms tidak berlaku", elapsed)
	}
	if n := e.count(t, "SELECT count(*) FROM complaints") + e.count(t, "SELECT count(*) FROM idempotency_keys WHERE key = 'cmp-lock-0001'"); n != 0 {
		t.Fatalf("tersisa %d baris setelah 503", n)
	}
	if r := e.submit(p, "cmp-lock-0001", msg); r.Code != 202 {
		t.Fatalf("ulang dengan key sama: %d", r.Code)
	}
}

// P2 + P3: lewat middleware nyata, trace_id request tersimpan; teks keluhan tidak muncul di respons, respons
// idempotency, atau log.
func TestReviewP2P3_TraceStoredAndTextNeverLeaks(t *testing.T) {
	e := newEnv(t)
	p := e.placeOrder(t, "P-1")
	var logs bytes.Buffer
	log, _ := logging.New(&logs, "info", "pilot-order", "test", "test")
	h := httpx.Chain(e.mux, httpx.Options{Logger: log, Timeout: 2 * time.Second, Registry: prometheus.NewRegistry()})
	secretText := "rahasia-unik-keluhan paket hilang di jalan"
	req := httptest.NewRequest(http.MethodPost, "http://example.test/v1/orders/"+p.OrderID+"/complaints", strings.NewReader(body(secretText)))
	req.Header.Set("Authorization", "Bearer "+p.Token)
	req.Header.Set("Idempotency-Key", "cmp-trace-0001")
	req.Header.Set("traceparent", "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 202 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	var trace string
	var respBody []byte
	ctx := context.Background()
	if err := e.pool.QueryRow(ctx, "SELECT coalesce(trace_id, '') FROM complaints").Scan(&trace); err != nil || trace != "0af7651916cd43dd8448eb211c80319c" {
		t.Fatalf("trace_id = %q, %v", trace, err)
	}
	if err := e.pool.QueryRow(ctx, "SELECT response_body FROM idempotency_keys WHERE key = 'cmp-trace-0001'").Scan(&respBody); err != nil {
		t.Fatal(err)
	}
	for where, s := range map[string]string{"respons": rec.Body.String(), "respons idempotency": string(respBody), "log": logs.String()} {
		if strings.Contains(s, "rahasia-unik") {
			t.Errorf("teks keluhan bocor di %s", where)
		}
	}
}

// S1: Retry-After 429 = sisa waktu sampai keluhan tertua di jendela 24 jam kedaluwarsa (bukan konstanta 1 jam).
func TestReviewS1_RetryAfterReflectsWindow(t *testing.T) {
	e := newEnv(t)
	p := e.placeOrder(t, "P-1")
	for i := range 5 {
		if r := e.submit(p, "cmp-win-000"+strconv.Itoa(i), msg); r.Code != 202 {
			t.Fatalf("awal: %d", r.Code)
		}
	}
	if _, err := e.pool.Exec(context.Background(), "UPDATE complaints SET created_at = now() - interval '22 hours'"); err != nil {
		t.Fatal(err)
	}
	r := e.submit(p, "cmp-win-0099", msg)
	sec, err := strconv.Atoi(r.Header().Get("Retry-After"))
	if r.Code != 429 || err != nil || sec < 7000 || sec > 7300 { // ± 2 jam tersisa (berbeda dari konstanta 3600)
		t.Fatalf("Retry-After = %q (status %d), ingin ± 7200 detik tersisa", r.Header().Get("Retry-After"), r.Code)
	}
}

// S2: pesan hanya spasi (atau < 10 karakter setelah dirapikan) ditolak.
func TestReviewS2_BlankMessage(t *testing.T) {
	e := newEnv(t)
	p := e.placeOrder(t, "P-1")
	for i, m := range []string{strings.Repeat(" ", 12), "  pendek \n\t   "} {
		if r := e.submit(p, "cmp-blank-00"+strconv.Itoa(i), m); r.Code != http.StatusBadRequest {
			t.Errorf("pesan %q: %d", m, r.Code)
		}
	}
}
