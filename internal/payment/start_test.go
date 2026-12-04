package payment_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/yswijaya0106/pilot-project/internal/cart"
	"github.com/yswijaya0106/pilot-project/internal/order"
	"github.com/yswijaya0106/pilot-project/internal/payment"
	"github.com/yswijaya0106/pilot-project/internal/platform/db/dbtest"
)

const checkoutBody = `{"customer":{"name":"Budi Uji","email":"budi.uji@example.test","phone":"+6281200000001"},"shipping_address":"Jl. Contoh No. 1, Jakarta"}`

type env struct {
	pool *pgxpool.Pool
	mux  *http.ServeMux
	svc  *payment.Service
}

func newEnv(t *testing.T) env {
	t.Helper()
	pool := dbtest.New(t)
	mux := http.NewServeMux()
	carts := cart.NewRepository(pool)
	cart.NewHandler(carts).Register(mux)
	order.NewHandler(order.NewService(pool, carts), prometheus.NewRegistry()).Register(mux)
	svc := payment.NewService(pool)
	payment.NewHandler(svc, payment.NewVerifier(webhookSecret, time.Now), prometheus.NewRegistry()).Register(mux)
	return env{pool: pool, mux: mux, svc: svc}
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

type placed struct{ OrderID, CartID, Token, ProductID string }

// placeOrder membuat order PENDING_PAYMENT lewat API checkout: qty × produk seharga price.
func (e env) placeOrder(t *testing.T, sku string, price int64, qty int) placed {
	t.Helper()
	ctx := context.Background()
	var pid string
	if err := e.pool.QueryRow(ctx, `INSERT INTO products (sku, name, price_amount) VALUES ($1, $2, $3) RETURNING id`, sku, "Produk "+sku, price).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, "INSERT INTO stock (product_id, on_hand) VALUES ($1, 100)", pid); err != nil {
		t.Fatal(err)
	}
	rec := e.do(http.MethodPost, "/v1/carts", "", "", "")
	var c struct{ ID, Token string }
	if err := json.Unmarshal(rec.Body.Bytes(), &c); err != nil || rec.Code != 201 {
		t.Fatalf("buat keranjang: %d %s", rec.Code, rec.Body.String())
	}
	if r := e.do(http.MethodPut, "/v1/carts/"+c.ID+"/items/"+pid, c.Token, "", fmt.Sprintf(`{"quantity":%d}`, qty)); r.Code != 200 {
		t.Fatalf("isi keranjang: %d %s", r.Code, r.Body.String())
	}
	r := e.do(http.MethodPost, "/v1/carts/"+c.ID+"/checkout", c.Token, "checkout-"+sku, checkoutBody)
	var o struct{ ID string }
	if err := json.Unmarshal(r.Body.Bytes(), &o); err != nil || r.Code != 201 {
		t.Fatalf("checkout: %d %s", r.Code, r.Body.String())
	}
	return placed{OrderID: o.ID, CartID: c.ID, Token: c.Token, ProductID: pid}
}

func (e env) start(p placed, key string) *httptest.ResponseRecorder {
	return e.do(http.MethodPost, "/v1/orders/"+p.OrderID+"/payments", p.Token, key, "")
}

func (e env) count(t *testing.T, q string, args ...any) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

type paymentJSON struct {
	ID          string `json:"id"`
	OrderID     string `json:"order_id"`
	ProviderRef string `json:"provider_ref"`
	Status      string `json:"status"`
	Amount      struct {
		Amount   int64  `json:"amount"`
		Currency string `json:"currency"`
	} `json:"amount"`
	PayURL    string    `json:"pay_url"`
	CreatedAt time.Time `json:"created_at"`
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

var refPattern = regexp.MustCompile(`^fp_[A-Za-z0-9_-]{22}$`)

// TC-003-1 (AC-003-1): mulai bayar membuat pembayaran PENDING sejumlah total order.
func TestTC003_1_StartPayment(t *testing.T) {
	e := newEnv(t)
	p := e.placeOrder(t, "P-1", 150000, 2)
	rec := e.start(p, "pay-key-0001")
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	got := checkPayment(t, rec, p.OrderID, 300000)
	if n := e.count(t, "SELECT count(*) FROM payments WHERE order_id = $1 AND status = 'PENDING' AND amount = 300000 AND provider_ref = $2", p.OrderID, got.ProviderRef); n != 1 {
		t.Fatalf("baris payments = %d", n)
	}
}

// checkPayment memeriksa body Payment PENDING untuk order dengan jumlah want.
func checkPayment(t *testing.T, rec *httptest.ResponseRecorder, orderID string, want int64) paymentJSON {
	t.Helper()
	var got paymentJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Status != "PENDING" || got.OrderID != orderID || got.Amount.Amount != want || got.Amount.Currency != "IDR" {
		t.Fatalf("payment = %+v", got)
	}
	if !refPattern.MatchString(got.ProviderRef) {
		t.Fatalf("provider_ref = %q", got.ProviderRef)
	}
	if !strings.Contains(got.PayURL, ".invalid/") || !strings.HasSuffix(got.PayURL, got.ProviderRef) {
		t.Fatalf("pay_url = %q", got.PayURL)
	}
	return got
}

// TC-003-2 (AC-003-1): key sama → 201 dengan body identik, tetap satu pembayaran.
func TestTC003_2_StartPaymentIdempotent(t *testing.T) {
	e := newEnv(t)
	p := e.placeOrder(t, "P-1", 150000, 2)
	first := e.start(p, "pay-key-0001")
	second := e.start(p, "pay-key-0001")
	if first.Code != 201 || second.Code != 201 {
		t.Fatalf("status = %d, %d", first.Code, second.Code)
	}
	if !bytes.Equal(first.Body.Bytes(), second.Body.Bytes()) {
		t.Fatalf("replay berbeda:\n%s\n%s", first.Body.String(), second.Body.String())
	}
	if n := e.count(t, "SELECT count(*) FROM payments WHERE order_id = $1", p.OrderID); n != 1 {
		t.Fatalf("baris payments = %d", n)
	}
}

// TC-003-3 (AC-003-2): order PAID, EXPIRED, atau lewat expires_at (job belum jalan) → 409 ORDER_NOT_PAYABLE.
func TestTC003_3_OrderNotPayable(t *testing.T) {
	e := newEnv(t)
	cases := map[string]string{
		"paid":        "UPDATE orders SET status = 'PAID' WHERE id = $1",
		"expired":     "UPDATE orders SET status = 'EXPIRED' WHERE id = $1",
		"lewat waktu": "UPDATE orders SET expires_at = now() - interval '1 second' WHERE id = $1",
	}
	i := 0
	for name, q := range cases {
		i++
		p := e.placeOrder(t, fmt.Sprintf("P-%d", i), 1000, 1)
		if _, err := e.pool.Exec(context.Background(), q, p.OrderID); err != nil {
			t.Fatal(err)
		}
		rec := e.start(p, "pay-key-0001")
		if rec.Code != http.StatusConflict || errCode(t, rec) != "ORDER_NOT_PAYABLE" {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
		if n := e.count(t, "SELECT count(*) FROM payments WHERE order_id = $1", p.OrderID); n != 0 {
			t.Errorf("%s: pembayaran dibuat", name)
		}
	}
}

// TC-003-4 (AC-003-2): pembayaran aktif → 409 PAYMENT_IN_PROGRESS.
func TestTC003_4_PaymentInProgress(t *testing.T) {
	e := newEnv(t)
	p := e.placeOrder(t, "P-1", 1000, 1)
	if rec := e.start(p, "pay-key-0001"); rec.Code != 201 {
		t.Fatalf("pertama: %d %s", rec.Code, rec.Body.String())
	}
	rec := e.start(p, "pay-key-0002")
	if rec.Code != http.StatusConflict || errCode(t, rec) != "PAYMENT_IN_PROGRESS" {
		t.Fatalf("kedua: %d %s", rec.Code, rec.Body.String())
	}
}

// TC-003-4 (AC-003-2, konkurensi): permintaan bersamaan dengan key berbeda → tepat satu 201, sisanya 409.
func TestTC003_4_ConcurrentStartsCreateOne(t *testing.T) {
	e := newEnv(t)
	q := e.placeOrder(t, "P-2", 1000, 1)
	const n = 10
	codes := make([]int, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := e.start(q, fmt.Sprintf("pay-conc-%04d", i))
			codes[i] = r.Code
			if r.Code != 201 && (r.Code != 409 || errCode(t, r) != "PAYMENT_IN_PROGRESS") {
				t.Errorf("permintaan %d: %d %s", i, r.Code, r.Body.String())
			}
		}()
	}
	wg.Wait()
	created := 0
	for _, c := range codes {
		if c == 201 {
			created++
		}
	}
	if created != 1 {
		t.Fatalf("201 = %d, kode %v", created, codes)
	}
	if c := e.count(t, "SELECT count(*) FROM payments WHERE order_id = $1", q.OrderID); c != 1 {
		t.Fatalf("baris payments = %d", c)
	}
}

// TC-003-5 (AC-003-2): tanpa token, token keranjang lain, dan order tidak ada → 404 ORDER_NOT_FOUND identik.
func TestTC003_5_NotFoundIsUniform(t *testing.T) {
	e := newEnv(t)
	a := e.placeOrder(t, "P-1", 1000, 1)
	b := e.placeOrder(t, "P-2", 1000, 1)
	reqs := map[string]*httptest.ResponseRecorder{
		"tanpa token":   e.do(http.MethodPost, "/v1/orders/"+a.OrderID+"/payments", "", "pay-key-0001", ""),
		"token lain":    e.do(http.MethodPost, "/v1/orders/"+a.OrderID+"/payments", b.Token, "pay-key-0001", ""),
		"order tak ada": e.do(http.MethodPost, "/v1/orders/0b9a4f3e-8a2c-4d1e-9f00-1234567890ab/payments", a.Token, "pay-key-0001", ""),
	}
	var first string
	for name, rec := range reqs {
		if rec.Code != http.StatusNotFound || errCode(t, rec) != "ORDER_NOT_FOUND" {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
		if first == "" {
			first = rec.Body.String()
		} else if rec.Body.String() != first {
			t.Errorf("%s: body berbeda: %s vs %s", name, rec.Body.String(), first)
		}
	}
	if n := e.count(t, "SELECT count(*) FROM payments"); n != 0 {
		t.Fatalf("pembayaran dibuat: %d", n)
	}
}

// Validasi input sebelum DB, dan key checkout tidak bisa dipakai ulang untuk pembayaran (hash memuat operasi).
func TestStartPaymentValidationAndKeyReuse(t *testing.T) {
	e := newEnv(t)
	p := e.placeOrder(t, "P-1", 1000, 1)
	for name, rec := range map[string]*httptest.ResponseRecorder{
		"id bukan uuid": e.do(http.MethodPost, "/v1/orders/bukan-uuid/payments", p.Token, "pay-key-0001", ""),
		"tanpa key":     e.do(http.MethodPost, "/v1/orders/"+p.OrderID+"/payments", p.Token, "", ""),
		"key tidak sah": e.do(http.MethodPost, "/v1/orders/"+p.OrderID+"/payments", p.Token, "pendek", ""),
	} {
		if rec.Code != http.StatusBadRequest || errCode(t, rec) != "VALIDATION_ERROR" {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	rec := e.start(p, "checkout-P-1") // key yang dipakai checkout keranjang ini
	if rec.Code != http.StatusUnprocessableEntity || errCode(t, rec) != "IDEMPOTENCY_KEY_REUSED" {
		t.Fatalf("key checkout dipakai ulang: %d %s", rec.Code, rec.Body.String())
	}
	if n := e.count(t, "SELECT count(*) FROM payments"); n != 0 {
		t.Fatalf("pembayaran dibuat: %d", n)
	}
}

// Order dipegang FOR NO KEY UPDATE oleh transaksi lain (seperti webhook/job): mulai bayar harus menunggu kunci order
// (bukan lolos lewat INSERT yang hanya butuh KEY SHARE) dan gagal cepat lewat lock_timeout 500 ms (bukan
// statement_timeout 1 s) → 503 UNAVAILABLE, key tidak terpakai (aman diulang). Review security T2, temuan 1 & 2b.
func TestStartPaymentLockTimeoutIsRetryable(t *testing.T) {
	e := newEnv(t)
	p := e.placeOrder(t, "P-1", 1000, 1)
	ctx := context.Background()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "SELECT 1 FROM orders WHERE id = $1 FOR NO KEY UPDATE", p.OrderID); err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	rec := e.start(p, "pay-key-0001")
	elapsed := time.Since(began)
	_ = tx.Rollback(ctx)
	if rec.Code != http.StatusServiceUnavailable || errCode(t, rec) != "UNAVAILABLE" {
		t.Fatalf("saat terkunci: %d %s", rec.Code, rec.Body.String())
	}
	if elapsed >= 900*time.Millisecond {
		t.Fatalf("menunggu %v: lock_timeout 500 ms tidak berlaku (yang memutus statement_timeout)", elapsed)
	}
	if rec := e.start(p, "pay-key-0001"); rec.Code != 201 {
		t.Fatalf("ulang dengan key sama: %d %s", rec.Code, rec.Body.String())
	}
}

// provider_ref: format kontrak dan acak (128 bit).
func TestNewProviderRef(t *testing.T) {
	seen := map[string]bool{}
	for range 1000 {
		r, err := payment.NewProviderRef()
		if err != nil {
			t.Fatal(err)
		}
		if !refPattern.MatchString(r) || seen[r] {
			t.Fatalf("provider_ref %q tidak valid atau berulang", r)
		}
		seen[r] = true
	}
}

// Review security T2 saran 2: id order huruf besar adalah order yang sama; key sama → replay identik, bukan 422.
func TestStartPaymentCanonicalOrderID(t *testing.T) {
	e := newEnv(t)
	p := e.placeOrder(t, "P-1", 1000, 1)
	first := e.start(p, "pay-key-0001")
	upper := p
	upper.OrderID = strings.ToUpper(p.OrderID)
	second := e.start(upper, "pay-key-0001")
	if first.Code != 201 || second.Code != 201 || !bytes.Equal(first.Body.Bytes(), second.Body.Bytes()) {
		t.Fatalf("huruf besar: %d %s / %d %s", first.Code, first.Body.String(), second.Code, second.Body.String())
	}
	third := e.start(upper, "pay-key-0002")
	if third.Code != http.StatusConflict {
		t.Fatalf("key baru, id huruf besar: %d %s", third.Code, third.Body.String())
	}
	if got := checkPayment(t, first, p.OrderID, 1000); got.OrderID != strings.ToLower(got.OrderID) {
		t.Fatalf("order_id tidak kanonik: %s", got.OrderID)
	}
}

// Review security T2 saran 3 (analog AC-002-10): N permintaan bersamaan dengan key sama → semua 201, body identik,
// satu pembayaran.
func TestStartPaymentSameKeyConcurrently(t *testing.T) {
	e := newEnv(t)
	p := e.placeOrder(t, "P-1", 1000, 1)
	const n = 10
	bodies := make([]string, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := e.start(p, "pay-same-0001")
			if r.Code != 201 {
				t.Errorf("permintaan %d: %d %s", i, r.Code, r.Body.String())
			}
			bodies[i] = r.Body.String()
		}()
	}
	wg.Wait()
	for i := 1; i < n; i++ {
		if bodies[i] != bodies[0] {
			t.Fatalf("body berbeda:\n%s\n%s", bodies[0], bodies[i])
		}
	}
	if c := e.count(t, "SELECT count(*) FROM payments WHERE order_id = $1", p.OrderID); c != 1 {
		t.Fatalf("baris payments = %d", c)
	}
}
