package order_test

import (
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
	"github.com/yswijaya0106/pilot-project/internal/order"
	"github.com/yswijaya0106/pilot-project/internal/platform/db/dbtest"
)

const body = `{"customer":{"name":"Budi Uji","email":"budi.uji@example.test","phone":"+6281200000001"},"shipping_address":"Jl. Contoh No. 1, Jakarta"}`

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
	return env{pool: pool, mux: mux}
}

type cartRef struct{ ID, Token string }

func (e env) do(method, target, token, key, payload string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(payload))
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

func (e env) product(t *testing.T, sku string, price int64, onHand int) string {
	t.Helper()
	var id string
	ctx := context.Background()
	if err := e.pool.QueryRow(ctx, `INSERT INTO products (sku, name, price_amount) VALUES ($1, $2, $3) RETURNING id`, sku, "Produk "+sku, price).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, "INSERT INTO stock (product_id, on_hand) VALUES ($1, $2)", id, onHand); err != nil {
		t.Fatal(err)
	}
	return id
}

func (e env) cartWith(t *testing.T, items map[string]int) cartRef {
	t.Helper()
	rec := e.do(http.MethodPost, "/v1/carts", "", "", "")
	var c cartRef
	if err := json.Unmarshal(rec.Body.Bytes(), &c); err != nil || rec.Code != 201 {
		t.Fatalf("buat keranjang: %d %s", rec.Code, rec.Body.String())
	}
	for pid, q := range items {
		if r := e.do(http.MethodPut, "/v1/carts/"+c.ID+"/items/"+pid, c.Token, "", fmt.Sprintf(`{"quantity":%d}`, q)); r.Code != 200 {
			t.Fatalf("isi keranjang: %d %s", r.Code, r.Body.String())
		}
	}
	return c
}

func (e env) checkout(c cartRef, key, payload string) *httptest.ResponseRecorder {
	return e.do(http.MethodPost, "/v1/carts/"+c.ID+"/checkout", c.Token, key, payload)
}

// checkoutRetrying mengulang checkout dengan key yang sama selama respons 503 (maks 3 retry), seperti klien yang
// mengikuti kontrak "503 aman diulang dengan key yang sama". Status lain dikembalikan apa adanya.
func (e env) checkoutRetrying(c cartRef, key, payload string) (*httptest.ResponseRecorder, int) {
	rec := e.checkout(c, key, payload)
	n := 0
	for ; rec.Code == http.StatusServiceUnavailable && n < 3; n++ {
		time.Sleep(time.Duration(50*(n+1)) * time.Millisecond)
		rec = e.checkout(c, key, payload)
	}
	return rec, n
}

func (e env) reserved(t *testing.T, pid string) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(context.Background(), "SELECT reserved FROM stock WHERE product_id = $1", pid).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (e env) count(t *testing.T, q string, args ...any) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

type orderJSON struct {
	ID     string `json:"id"`
	CartID string `json:"cart_id"`
	Status string `json:"status"`
	Items  []struct {
		ProductID string `json:"product_id"`
		Quantity  int    `json:"quantity"`
		UnitPrice struct {
			Amount int64 `json:"amount"`
		} `json:"unit_price"`
	} `json:"items"`
	Total struct {
		Amount int64 `json:"amount"`
	} `json:"total"`
	ExpiresAt time.Time `json:"expires_at"`
	CreatedAt time.Time `json:"created_at"`
}

func errCode(rec *httptest.ResponseRecorder) string {
	var b struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &b)
	return b.Error.Code
}

// TC-002-11 (AC-002-6): checkout berhasil.
func TestTC002_11_CheckoutSucceeds(t *testing.T) {
	e := newEnv(t)
	a, b := e.product(t, "P-A", 150000, 5), e.product(t, "P-B", 20000, 5)
	c := e.cartWith(t, map[string]int{a: 2, b: 1})
	rec := e.checkout(c, "checkout-0001", body)
	var o orderJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &o); err != nil || rec.Code != http.StatusCreated {
		t.Fatalf("checkout: %d %s", rec.Code, rec.Body.String())
	}
	if o.Status != "PENDING_PAYMENT" || o.CartID != c.ID || o.Total.Amount != 320000 || len(o.Items) != 2 {
		t.Fatalf("order = %+v", o)
	}
	assertPaymentWindow(t, o)
	if e.reserved(t, a) != 2 || e.reserved(t, b) != 1 {
		t.Fatalf("reserved A=%d B=%d, want 2 dan 1", e.reserved(t, a), e.reserved(t, b))
	}
	assertNoPII(t, rec.Body.String())
}

// assertPaymentWindow memastikan expires_at = created_at + 15 menit (REQ-002-5).
func assertPaymentWindow(t *testing.T, o orderJSON) {
	t.Helper()
	if d := o.ExpiresAt.Sub(o.CreatedAt); d < 15*time.Minute-time.Second || d > 15*time.Minute+time.Second {
		t.Fatalf("expires_at - created_at = %s, want 15 menit", d)
	}
}

// assertNoPII memastikan teks tidak memuat data pribadi sintetis dari body checkout (AC-002-12).
func assertNoPII(t *testing.T, text string) {
	t.Helper()
	for _, pii := range []string{"Budi", "example.test", "6281200000001", "Contoh"} {
		if strings.Contains(text, pii) {
			t.Fatalf("memuat data pribadi %q", pii)
		}
	}
}

// TC-002-12 (AC-002-6): harga snapshot tidak berubah walau harga produk berubah.
func TestTC002_12_PriceSnapshot(t *testing.T) {
	e := newEnv(t)
	a := e.product(t, "P-A", 150000, 5)
	c := e.cartWith(t, map[string]int{a: 2})
	var o orderJSON
	_ = json.Unmarshal(e.checkout(c, "checkout-0001", body).Body.Bytes(), &o)
	if _, err := e.pool.Exec(context.Background(), "UPDATE products SET price_amount = 999999 WHERE id = $1", a); err != nil {
		t.Fatal(err)
	}
	var price, total int64
	if err := e.pool.QueryRow(context.Background(), `SELECT oi.unit_price, o.total_amount FROM order_items oi JOIN orders o ON o.id = oi.order_id WHERE o.id = $1`, o.ID).Scan(&price, &total); err != nil {
		t.Fatal(err)
	}
	if price != 150000 || total != 300000 {
		t.Fatalf("snapshot harga %d total %d, want 150000 dan 300000", price, total)
	}
}

// TC-002-13 (AC-002-6): keranjang terkunci setelah checkout.
func TestTC002_13_CartLockedAfterCheckout(t *testing.T) {
	e := newEnv(t)
	a := e.product(t, "P-A", 1000, 5)
	c := e.cartWith(t, map[string]int{a: 1})
	e.checkout(c, "checkout-0001", body)
	rec := e.do(http.MethodPut, "/v1/carts/"+c.ID+"/items/"+a, c.Token, "", `{"quantity":2}`)
	if rec.Code != http.StatusConflict || errCode(rec) != "CART_CHECKED_OUT" {
		t.Fatalf("ubah setelah checkout: %d %s", rec.Code, rec.Body.String())
	}
	rec = e.checkout(c, "checkout-0002", body)
	if rec.Code != http.StatusConflict || errCode(rec) != "CART_CHECKED_OUT" {
		t.Fatalf("checkout kedua dengan key baru: %d %s", rec.Code, rec.Body.String())
	}
}

// TC-002-14 (AC-002-7): satu item kurang → tidak ada yang dipesan.
func TestTC002_14_ShortageRollsBackEverything(t *testing.T) {
	e := newEnv(t)
	a, b := e.product(t, "P-A", 1000, 5), e.product(t, "P-B", 1000, 1)
	c := e.cartWith(t, map[string]int{a: 2, b: 2})
	rec := e.checkout(c, "checkout-0001", body)
	var resp struct {
		Error struct {
			Code      string           `json:"code"`
			Shortages []order.Shortage `json:"shortages"`
		} `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if rec.Code != http.StatusConflict || resp.Error.Code != "OUT_OF_STOCK" || len(resp.Error.Shortages) != 1 ||
		resp.Error.Shortages[0] != (order.Shortage{ProductID: b, Requested: 2, Available: 1}) {
		t.Fatalf("stok kurang: %d %s", rec.Code, rec.Body.String())
	}
	if e.reserved(t, a) != 0 || e.reserved(t, b) != 0 || e.count(t, "SELECT count(*) FROM orders") != 0 {
		t.Fatal("ada stok dipesan atau order dibuat walau checkout gagal")
	}
	if r := e.do(http.MethodPut, "/v1/carts/"+c.ID+"/items/"+b, c.Token, "", `{"quantity":1}`); r.Code != 200 {
		t.Fatalf("keranjang tidak bisa diubah setelah stok kurang: %d", r.Code)
	}
	if r := e.checkout(c, "checkout-0001", body); r.Code != http.StatusCreated {
		t.Fatalf("checkout ulang dengan key yang sama setelah gagal: %d %s", r.Code, r.Body.String())
	}
}

// TC-002-15 (AC-002-7): produk dinonaktifkan setelah masuk keranjang dianggap stok 0.
func TestTC002_15_DeactivatedProduct(t *testing.T) {
	e := newEnv(t)
	a := e.product(t, "P-A", 1000, 5)
	c := e.cartWith(t, map[string]int{a: 1})
	if _, err := e.pool.Exec(context.Background(), "UPDATE products SET active = false WHERE id = $1", a); err != nil {
		t.Fatal(err)
	}
	rec := e.checkout(c, "checkout-0001", body)
	if rec.Code != http.StatusConflict || errCode(rec) != "OUT_OF_STOCK" || !strings.Contains(rec.Body.String(), `"available":0`) {
		t.Fatalf("produk nonaktif: %d %s", rec.Code, rec.Body.String())
	}
}

func TestCheckoutEmptyCart(t *testing.T) {
	e := newEnv(t)
	c := e.cartWith(t, nil)
	rec := e.checkout(c, "checkout-0001", body)
	if rec.Code != http.StatusBadRequest || errCode(rec) != "VALIDATION_ERROR" {
		t.Fatalf("keranjang kosong: %d %s", rec.Code, rec.Body.String())
	}
}

// TC-002-16 (AC-002-8): 50 checkout bersamaan pada stok 10 → tepat 10 berhasil, tanpa oversell.
func TestTC002_16_NoOversellUnderConcurrency(t *testing.T) {
	e := newEnv(t)
	p := e.product(t, "P-C", 1000, 10)
	carts := make([]cartRef, 50)
	for i := range carts {
		carts[i] = e.cartWith(t, map[string]int{p: 1})
	}
	codes := make([]int, len(carts))
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i, c := range carts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			codes[i] = e.checkout(c, fmt.Sprintf("concurrent-%04d", i), body).Code
		}()
	}
	close(start)
	wg.Wait()
	tally := map[int]int{}
	for _, code := range codes {
		tally[code]++
	}
	if tally[http.StatusCreated] != 10 || tally[http.StatusConflict] != 40 || len(tally) != 2 {
		t.Fatalf("hasil = %v, want 10 × 201 dan 40 × 409", tally)
	}
	if r := e.reserved(t, p); r != 10 {
		t.Fatalf("reserved = %d, want 10", r)
	}
}

// TC-002-17 (AC-002-8): keranjang dengan produk beririsan dalam urutan terbalik tidak deadlock.
func TestTC002_17_OverlappingProductsNoDeadlock(t *testing.T) {
	e := newEnv(t)
	d, f := e.product(t, "P-D", 1000, 1000), e.product(t, "P-E", 1000, 1000)
	var carts []cartRef
	for i := range 40 {
		if i%2 == 0 {
			carts = append(carts, e.cartWith(t, map[string]int{d: 1, f: 1}))
		} else {
			carts = append(carts, e.cartWith(t, map[string]int{f: 1, d: 1}))
		}
	}
	var wg sync.WaitGroup
	results := make([]*httptest.ResponseRecorder, len(carts))
	retries := make([]int, len(carts))
	start := make(chan struct{})
	for i, c := range carts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			results[i], retries[i] = e.checkoutRetrying(c, fmt.Sprintf("overlap-%04d", i), body)
		}()
	}
	close(start)
	wg.Wait()
	total := 0
	for i, r := range results {
		total += retries[i]
		if r.Code != http.StatusCreated {
			t.Fatalf("checkout %d: %d %s (setelah %d retry)", i, r.Code, r.Body.String(), retries[i])
		}
	}
	// 503 (lock_timeout 500 ms) di runner lambat boleh dipulihkan dengan key yang sama, seperti klien sungguhan
	// (keputusan PO 2026-12-06). Deadlock juga tampil sebagai 503 karena lock_timeout < deadlock_timeout, jadi
	// properti tanpa deadlock dijaga test deterministik stock.TestLockOrderedLocksInProductIDOrder; di sini
	// deadlock sistematis tetap ketahuan lewat batas retry (urutan kunci terbalik → hampir setiap checkout 503).
	t.Logf("retry 503: %d dari %d checkout", total, len(carts))
	if total > len(carts)/2 {
		t.Fatalf("retry 503 = %d dari %d: terlalu banyak, curigai urutan kunci (deadlock)", total, len(carts))
	}
	if e.reserved(t, d) != 40 || e.reserved(t, f) != 40 {
		t.Fatalf("reserved D=%d E=%d, want 40", e.reserved(t, d), e.reserved(t, f))
	}
}

// TC-002-18 (AC-002-9): replay dengan key dan isi sama → respons identik, tanpa pemesanan ulang.
func TestTC002_18_IdempotentReplay(t *testing.T) {
	e := newEnv(t)
	a := e.product(t, "P-A", 1000, 5)
	c := e.cartWith(t, map[string]int{a: 2})
	first := e.checkout(c, "checkout-0001", body)
	second := e.checkout(c, "checkout-0001", body)
	if first.Code != http.StatusCreated || second.Code != http.StatusCreated || first.Body.String() != second.Body.String() {
		t.Fatalf("replay: %d %s / %d %s", first.Code, first.Body.String(), second.Code, second.Body.String())
	}
	if e.reserved(t, a) != 2 || e.count(t, "SELECT count(*) FROM orders") != 1 {
		t.Fatal("replay memesan stok lagi atau membuat order kedua")
	}
}

// TC-002-19 (AC-002-9): key sama, isi berbeda → 422.
func TestTC002_19_KeyReusedWithDifferentBody(t *testing.T) {
	e := newEnv(t)
	a := e.product(t, "P-A", 1000, 5)
	c := e.cartWith(t, map[string]int{a: 1})
	e.checkout(c, "checkout-0001", body)
	other := strings.Replace(body, "Jl. Contoh No. 1", "Jl. Lain No. 2", 1)
	if rec := e.checkout(c, "checkout-0001", other); rec.Code != http.StatusUnprocessableEntity || errCode(rec) != "IDEMPOTENCY_KEY_REUSED" {
		t.Fatalf("key dipakai ulang: %d %s", rec.Code, rec.Body.String())
	}
}

// TC-002-21 (AC-002-10): dua checkout bersamaan dengan key sama → satu order.
func TestTC002_21_SameKeyConcurrently(t *testing.T) {
	e := newEnv(t)
	a := e.product(t, "P-A", 1000, 10) // 10 putaran × 1 unit
	for round := range 10 {
		c := e.cartWith(t, map[string]int{a: 1})
		var wg sync.WaitGroup
		res := make([]*httptest.ResponseRecorder, 2)
		start := make(chan struct{})
		for i := range res {
			wg.Add(1)
			go func() { defer wg.Done(); <-start; res[i] = e.checkout(c, "same-key-0001", body) }()
		}
		close(start)
		wg.Wait()
		for _, r := range res {
			if r.Code == http.StatusConflict && errCode(r) == "REQUEST_IN_PROGRESS" {
				r = e.checkout(c, "same-key-0001", body)
			}
			if r.Code != http.StatusCreated {
				t.Fatalf("putaran %d: %d %s", round, r.Code, r.Body.String())
			}
		}
		if n := e.count(t, "SELECT count(*) FROM orders WHERE cart_id = $1", c.ID); n != 1 {
			t.Fatalf("putaran %d: %d order, want 1", round, n)
		}
	}
	if r := e.reserved(t, a); r != 10 {
		t.Fatalf("reserved = %d, want 10 (satu per putaran)", r)
	}
}

// TC-002-25 (AC-002-13): riwayat status saat order dibuat.
func TestTC002_25_StatusHistoryOnCreate(t *testing.T) {
	e := newEnv(t)
	a := e.product(t, "P-A", 1000, 5)
	c := e.cartWith(t, map[string]int{a: 1})
	var o orderJSON
	_ = json.Unmarshal(e.checkout(c, "checkout-0001", body).Body.Bytes(), &o)
	var from *string
	var to, reason string
	n := e.count(t, "SELECT count(*) FROM order_status_history WHERE order_id = $1", o.ID)
	err := e.pool.QueryRow(context.Background(), "SELECT from_status, to_status, reason FROM order_status_history WHERE order_id = $1", o.ID).Scan(&from, &to, &reason)
	if err != nil || n != 1 || from != nil || to != "PENDING_PAYMENT" || reason != "checkout" {
		t.Fatalf("riwayat: n=%d from=%v to=%s reason=%s err=%v", n, from, to, reason, err)
	}
}

// Review keamanan T3 temuan 1: dua checkout bersamaan pada keranjang yang sama dengan key berbeda
// tidak boleh deadlock; tepat satu 201 dan satu 409 CART_CHECKED_OUT, tanpa 5xx.
func TestSameCartDifferentKeysConcurrently(t *testing.T) {
	e := newEnv(t)
	a := e.product(t, "P-A", 1000, 100)
	for round := range 20 {
		c := e.cartWith(t, map[string]int{a: 1})
		res := make([]*httptest.ResponseRecorder, 2)
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i := range res {
			wg.Add(1)
			go func() { defer wg.Done(); <-start; res[i] = e.checkout(c, fmt.Sprintf("double-click-%d", i), body) }()
		}
		close(start)
		wg.Wait()
		codes := map[int]int{res[0].Code: 1}
		codes[res[1].Code]++
		if codes[http.StatusCreated] != 1 || codes[http.StatusConflict] != 1 {
			t.Fatalf("putaran %d: %d %s / %d %s", round, res[0].Code, res[0].Body.String(), res[1].Code, res[1].Body.String())
		}
	}
}

// Review keamanan T3 temuan 2: menunggu kunci stok terlalu lama → 503 UNAVAILABLE (aman diulang), bukan 500.
func TestLockWaitReturns503(t *testing.T) {
	e := newEnv(t)
	a := e.product(t, "P-A", 1000, 10)
	c := e.cartWith(t, map[string]int{a: 1})
	ctx := context.Background()
	holder, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(ctx) }()
	if _, err := holder.Exec(ctx, "SELECT 1 FROM stock WHERE product_id = $1 FOR UPDATE", a); err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	rec := e.checkout(c, "lock-wait-0001", body)
	if rec.Code != http.StatusServiceUnavailable || errCode(rec) != "UNAVAILABLE" {
		t.Fatalf("checkout saat stok terkunci: %d %s (setelah %s)", rec.Code, rec.Body.String(), time.Since(started))
	}
	if err := holder.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if rec := e.checkout(c, "lock-wait-0001", body); rec.Code != http.StatusCreated {
		t.Fatalf("ulang dengan key yang sama setelah kunci dilepas: %d %s", rec.Code, rec.Body.String())
	}
}
