package complaint_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/yswijaya0106/pilot-project/internal/cart"
	"github.com/yswijaya0106/pilot-project/internal/complaint"
	"github.com/yswijaya0106/pilot-project/internal/order"
	"github.com/yswijaya0106/pilot-project/internal/platform/db/dbtest"
)

const checkoutBody = `{"customer":{"name":"Budi Uji","email":"budi.uji@example.test","phone":"+6281200000001"},"shipping_address":"Jl. Contoh No. 1, Jakarta"}`

type env struct {
	pool *pgxpool.Pool
	mux  *http.ServeMux
}

func newEnv(t *testing.T) env {
	t.Helper()
	pool := dbtest.New(t)
	mux := http.NewServeMux()
	carts := cart.NewRepository(pool)
	cart.NewHandler(carts).Register(mux)
	order.NewHandler(order.NewService(pool, carts), prometheus.NewRegistry()).Register(mux)
	complaint.NewHandler(complaint.NewService(pool), prometheus.NewRegistry()).Register(mux)
	return env{pool: pool, mux: mux}
}

func (e env) do(method, target, token, key, payload string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "http://example.test"+target, strings.NewReader(payload))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, req)
	return rec
}

type placed struct{ OrderID, Token string }

func (e env) placeOrder(t *testing.T, sku string) placed {
	t.Helper()
	ctx := context.Background()
	var pid string
	if err := e.pool.QueryRow(ctx, `INSERT INTO products (sku, name, price_amount) VALUES ($1, $1, 1000) RETURNING id`, sku).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, "INSERT INTO stock (product_id, on_hand) VALUES ($1, 100)", pid); err != nil {
		t.Fatal(err)
	}
	rec := e.do(http.MethodPost, "/v1/carts", "", "", "")
	var c struct{ ID, Token string }
	if err := json.Unmarshal(rec.Body.Bytes(), &c); err != nil || rec.Code != 201 {
		t.Fatalf("keranjang: %d %s", rec.Code, rec.Body.String())
	}
	if r := e.do(http.MethodPut, "/v1/carts/"+c.ID+"/items/"+pid, c.Token, "", `{"quantity":1}`); r.Code != 200 {
		t.Fatalf("isi: %d %s", r.Code, r.Body.String())
	}
	r := e.do(http.MethodPost, "/v1/carts/"+c.ID+"/checkout", c.Token, "co-"+sku+"-0001", checkoutBody)
	var o struct{ ID string }
	if err := json.Unmarshal(r.Body.Bytes(), &o); err != nil || r.Code != 201 {
		t.Fatalf("checkout: %d %s", r.Code, r.Body.String())
	}
	return placed{OrderID: o.ID, Token: c.Token}
}

func body(msg string) string {
	b, _ := json.Marshal(map[string]string{"message": msg})
	return string(b)
}

func (e env) submit(p placed, key, msg string) *httptest.ResponseRecorder {
	return e.do(http.MethodPost, "/v1/orders/"+p.OrderID+"/complaints", p.Token, key, body(msg))
}

func (e env) count(t *testing.T, q string, args ...any) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func errCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var b struct {
		Error struct{ Code string } `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
		t.Fatalf("body error tidak valid: %s", rec.Body.String())
	}
	return b.Error.Code
}

const msg = "Paket belum sampai padahal sudah lima hari, tolong dicek."

// TC-004-1 (AC-004-1): kirim keluhan 10 dan 2.000 karakter → 202 RECEIVED, baris + riwayat; teks disimpan dengan
// nomor kartu/NIK tersamar (REQ-004-4) dan trace_id request.
func TestTC004_1_SubmitComplaint(t *testing.T) {
	e := newEnv(t)
	p := e.placeOrder(t, "P-1")
	for i, m := range []string{"1234567890", strings.Repeat("é", 2000), "kartu 4111 1111 1111 1111 terdebet dua kali"} {
		rec := e.submit(p, fmt.Sprintf("cmp-key-%04d", i), m)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("pesan %d: %d %s", i, rec.Code, rec.Body.String())
		}
		var got struct{ ID, OrderID, Status string }
		if err := json.Unmarshal(rec.Body.Bytes(), &struct {
			ID      *string `json:"id"`
			OrderID *string `json:"order_id"`
			Status  *string `json:"status"`
		}{&got.ID, &got.OrderID, &got.Status}); err != nil || got.Status != "RECEIVED" || got.OrderID != p.OrderID {
			t.Fatalf("respons %d: %s", i, rec.Body.String())
		}
		if n := e.count(t, `SELECT count(*) FROM complaint_status_history WHERE complaint_id = $1 AND from_status IS NULL AND to_status = 'RECEIVED'`, got.ID); n != 1 {
			t.Fatalf("riwayat pesan %d = %d", i, n)
		}
	}
	var stored string
	if err := e.pool.QueryRow(context.Background(), "SELECT message FROM complaints WHERE message LIKE 'kartu%'").Scan(&stored); err != nil || strings.Contains(stored, "4111") || !strings.Contains(stored, "[ANGKA]") {
		t.Fatalf("nomor kartu tersimpan: %q %v", stored, err)
	}
}

// TC-004-2 (AC-004-1): key sama + isi sama → 202 identik, 1 baris; key sama + isi beda → 422.
func TestTC004_2_SubmitIdempotent(t *testing.T) {
	e := newEnv(t)
	p := e.placeOrder(t, "P-1")
	a, b := e.submit(p, "cmp-key-0001", msg), e.submit(p, "cmp-key-0001", msg)
	if a.Code != 202 || b.Code != 202 || !bytes.Equal(a.Body.Bytes(), b.Body.Bytes()) {
		t.Fatalf("replay: %d %s / %d %s", a.Code, a.Body.String(), b.Code, b.Body.String())
	}
	if c := e.submit(p, "cmp-key-0001", msg+" lagi"); c.Code != http.StatusUnprocessableEntity || errCode(t, c) != "IDEMPOTENCY_KEY_REUSED" {
		t.Fatalf("isi beda: %d %s", c.Code, c.Body.String())
	}
	if n := e.count(t, "SELECT count(*) FROM complaints WHERE order_id = $1", p.OrderID); n != 1 {
		t.Fatalf("baris = %d", n)
	}
}

// TC-004-3 (AC-004-2): tanpa token, token lain, order tidak ada → 404 identik; tidak ada baris.
func TestTC004_3_NotFoundIsUniform(t *testing.T) {
	e := newEnv(t)
	a, b := e.placeOrder(t, "P-1"), e.placeOrder(t, "P-2")
	recs := []*httptest.ResponseRecorder{
		e.do(http.MethodPost, "/v1/orders/"+a.OrderID+"/complaints", "", "cmp-key-0001", body(msg)),
		e.do(http.MethodPost, "/v1/orders/"+a.OrderID+"/complaints", b.Token, "cmp-key-0001", body(msg)),
		e.do(http.MethodPost, "/v1/orders/0b9a4f3e-8a2c-4d1e-9f00-1234567890ab/complaints", a.Token, "cmp-key-0001", body(msg)),
	}
	for i, r := range recs {
		if r.Code != http.StatusNotFound || r.Body.String() != recs[0].Body.String() {
			t.Errorf("kasus %d: %d %s", i, r.Code, r.Body.String())
		}
	}
	if n := e.count(t, "SELECT count(*) FROM complaints"); n != 0 {
		t.Fatalf("baris = %d", n)
	}
}

// TC-004-4 (AC-004-2): validasi pesan dan header.
func TestTC004_4_Validation(t *testing.T) {
	e := newEnv(t)
	p := e.placeOrder(t, "P-1")
	cases := map[string]*httptest.ResponseRecorder{
		"9 karakter":        e.submit(p, "cmp-key-0001", "123456789"),
		"2.001 karakter":    e.submit(p, "cmp-key-0002", strings.Repeat("a", 2001)),
		"field tak dikenal": e.do(http.MethodPost, "/v1/orders/"+p.OrderID+"/complaints", p.Token, "cmp-key-0003", `{"message":"`+msg+`","x":1}`),
		"body > 16 KB":      e.submit(p, "cmp-key-0004", strings.Repeat("a", 17*1024)),
		"key tidak valid":   e.submit(p, "pendek", msg),
		"id bukan uuid":     e.do(http.MethodPost, "/v1/orders/bukan/complaints", p.Token, "cmp-key-0005", body(msg)),
		"NUL di pesan":      e.submit(p, "cmp-key-0006", "paket rusak \x00 total"),
		"jadi pendek":       e.submit(p, "cmp-key-0007", "4111111111111111"), // setelah disamarkan < 10 karakter
	}
	for name, r := range cases {
		if r.Code != http.StatusBadRequest || errCode(t, r) != "VALIDATION_ERROR" {
			t.Errorf("%s: %d %s", name, r.Code, r.Body.String())
		}
	}
	if n := e.count(t, "SELECT count(*) FROM complaints"); n != 0 {
		t.Fatalf("baris = %d", n)
	}
}

// TC-004-5 (AC-004-3): 5 per order per 24 jam; yang berumur 25 jam tidak dihitung.
func TestTC004_5_RateLimit(t *testing.T) {
	e := newEnv(t)
	p := e.placeOrder(t, "P-1")
	for i := range 4 {
		if r := e.submit(p, fmt.Sprintf("cmp-key-%04d", i), msg); r.Code != 202 {
			t.Fatalf("ke-%d: %d", i+1, r.Code)
		}
	}
	if _, err := e.pool.Exec(context.Background(), "UPDATE complaints SET created_at = now() - interval '25 hours' WHERE id = (SELECT id FROM complaints LIMIT 1)"); err != nil {
		t.Fatal(err)
	}
	if r := e.submit(p, "cmp-key-0100", msg); r.Code != 202 { // 3 dalam 24 jam + 1 lama
		t.Fatalf("ke-5 (satu sudah 25 jam): %d %s", r.Code, r.Body.String())
	}
	if r := e.submit(p, "cmp-key-0101", msg); r.Code != 202 {
		t.Fatalf("ke-5 dalam 24 jam: %d %s", r.Code, r.Body.String())
	}
	r := e.submit(p, "cmp-key-0102", msg)
	if r.Code != http.StatusTooManyRequests || errCode(t, r) != "RATE_LIMITED" {
		t.Fatalf("ke-6: %d %s", r.Code, r.Body.String())
	}
	if r.Header().Get("Retry-After") == "" {
		t.Fatal("429 tanpa Retry-After")
	}
	if n := e.count(t, "SELECT count(*) FROM complaints WHERE created_at > now() - interval '24 hours'"); n != 5 {
		t.Fatalf("dalam 24 jam = %d", n)
	}
}

// TC-004-6 (AC-004-3, konkurensi): 4 keluhan ada, 5 permintaan bersamaan key berbeda → tepat 1 × 202, 4 × 429.
func TestTC004_6_RateLimitConcurrent(t *testing.T) {
	for round := range 5 {
		t.Run(fmt.Sprintf("putaran-%d", round), rateLimitRound)
	}
}

func rateLimitRound(t *testing.T) {
	e := newEnv(t)
	p := e.placeOrder(t, "P-1")
	for i := range 4 {
		if r := e.submit(p, fmt.Sprintf("cmp-key-%04d", i), msg); r.Code != 202 {
			t.Fatalf("awal: %d", r.Code)
		}
	}
	codes := make([]int, 5)
	var wg sync.WaitGroup
	for i := range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i] = e.submit(p, fmt.Sprintf("cmp-conc-%04d", i), msg).Code
		}()
	}
	wg.Wait()
	count := map[int]int{}
	for _, c := range codes {
		count[c]++
	}
	if count[202] != 1 || count[429] != 4 { // kedua cabang wajib terjadi (v1.18, 7.2)
		t.Fatalf("kode %v", codes)
	}
	if n := e.count(t, "SELECT count(*) FROM complaints WHERE order_id = $1", p.OrderID); n != 5 {
		t.Fatalf("baris = %d", n)
	}
}

// Hitungan batas diserialkan oleh kunci order (bukti deterministik; balapan acak TC-004-6 bisa lolos tanpa kunci):
// saat transaksi lain memegang order, kirim keluhan harus menunggu, lalu selesai setelah kunci dilepas.
func TestSubmitWaitsForOrderLock(t *testing.T) {
	e := newEnv(t)
	p := e.placeOrder(t, "P-1")
	ctx := context.Background()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "SELECT 1 FROM orders WHERE id = $1 FOR NO KEY UPDATE", p.OrderID); err != nil {
		t.Fatal(err)
	}
	done := make(chan int, 1)
	go func() { done <- e.submit(p, "cmp-lock-0001", msg).Code }()
	select {
	case code := <-done:
		_ = tx.Rollback(ctx)
		t.Fatalf("kirim keluhan tidak menunggu kunci order (status %d)", code)
	case <-time.After(200 * time.Millisecond):
	}
	_ = tx.Rollback(ctx)
	if code := <-done; code != http.StatusAccepted {
		t.Fatalf("setelah kunci dilepas: %d", code)
	}
}
