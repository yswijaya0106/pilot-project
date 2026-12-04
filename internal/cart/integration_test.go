package cart_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/yswijaya0106/pilot-project/internal/cart"
	"github.com/yswijaya0106/pilot-project/internal/platform/db/dbtest"
)

type money struct {
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
}

type cartJSON struct {
	ID     string `json:"id"`
	Token  string `json:"token"`
	Status string `json:"status"`
	Items  []struct {
		ProductID string `json:"product_id"`
		Quantity  int    `json:"quantity"`
		UnitPrice money  `json:"unit_price"`
		Subtotal  money  `json:"subtotal"`
	} `json:"items"`
	Total money `json:"total"`
}

type env struct {
	pool *pgxpool.Pool
	mux  *http.ServeMux
}

func newEnv(t *testing.T) env {
	t.Helper()
	pool := dbtest.New(t)
	mux := http.NewServeMux()
	cart.NewHandler(cart.NewRepository(pool)).Register(mux)
	return env{pool: pool, mux: mux}
}

func (e env) req(t *testing.T, method, target, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, r)
	return rec
}

func decodeCart(t *testing.T, rec *httptest.ResponseRecorder) cartJSON {
	t.Helper()
	var c cartJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &c); err != nil {
		t.Fatalf("body bukan keranjang: %s", rec.Body.String())
	}
	return c
}

func (e env) newCart(t *testing.T) cartJSON {
	t.Helper()
	rec := e.req(t, http.MethodPost, "/v1/carts", "", "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /v1/carts = %d %s", rec.Code, rec.Body.String())
	}
	return decodeCart(t, rec)
}

func (e env) product(t *testing.T, sku string, price int64, active bool) string {
	t.Helper()
	var id string
	err := e.pool.QueryRow(context.Background(),
		`INSERT INTO products (sku, name, price_amount, active) VALUES ($1, $2, $3, $4) RETURNING id`,
		sku, "Produk "+sku, price, active).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(context.Background(), "INSERT INTO stock (product_id, on_hand) VALUES ($1, 100)", id); err != nil {
		t.Fatal(err)
	}
	return id
}

func (e env) set(t *testing.T, c cartJSON, productID string, qty int) *httptest.ResponseRecorder {
	t.Helper()
	return e.req(t, http.MethodPut, "/v1/carts/"+c.ID+"/items/"+productID, c.Token, fmt.Sprintf(`{"quantity":%d}`, qty))
}

func errCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var b struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &b)
	return b.Error.Code
}

// TC-002-1 (AC-002-1): keranjang baru.
func TestTC002_1_CreateCart(t *testing.T) {
	e := newEnv(t)
	c := e.newCart(t)
	if len(c.ID) != 36 || len(c.Token) != 43 || c.Status != "OPEN" || len(c.Items) != 0 || c.Total.Amount != 0 || c.Total.Currency != "IDR" {
		t.Fatalf("keranjang baru = %+v", c)
	}
}

// TC-002-2 (AC-002-1): token unik dan hanya hash SHA-256 yang disimpan; GET tidak mengembalikan token.
func TestTC002_2_OnlyTokenHashStored(t *testing.T) {
	e := newEnv(t)
	seen := map[string]bool{}
	for range 100 {
		c := e.newCart(t)
		if seen[c.Token] {
			t.Fatal("token duplikat")
		}
		seen[c.Token] = true
		var stored []byte
		if err := e.pool.QueryRow(context.Background(), "SELECT token_hash FROM carts WHERE id = $1", c.ID).Scan(&stored); err != nil {
			t.Fatal(err)
		}
		want := sha256.Sum256([]byte(c.Token))
		if !bytes.Equal(stored, want[:]) || bytes.Contains(stored, []byte(c.Token)) {
			t.Fatal("kolom token_hash bukan SHA-256 token")
		}
		if got := e.req(t, http.MethodGet, "/v1/carts/"+c.ID, c.Token, ""); strings.Contains(got.Body.String(), c.Token) {
			t.Fatal("GET keranjang mengembalikan token")
		}
	}
}

// TC-002-3 (AC-002-2): tanpa token, token salah, token keranjang lain → 404 identik.
func TestTC002_3_UniformNotFound(t *testing.T) {
	e := newEnv(t)
	a, b := e.newCart(t), e.newCart(t)
	var bodies []string
	for _, tok := range []string{"", strings.Repeat("x", 43), b.Token} {
		rec := e.req(t, http.MethodGet, "/v1/carts/"+a.ID, tok, "")
		if rec.Code != http.StatusNotFound || errCode(t, rec) != "CART_NOT_FOUND" {
			t.Fatalf("token %q: %d %s", tok, rec.Code, rec.Body.String())
		}
		bodies = append(bodies, rec.Body.String())
	}
	missing := e.req(t, http.MethodGet, "/v1/carts/0b9a4f3e-8a2c-4d1e-9f00-1234567890ab", a.Token, "")
	bodies = append(bodies, missing.Body.String())
	for _, body := range bodies[1:] {
		if body != bodies[0] {
			t.Fatalf("respons 404 tidak identik: %q vs %q", bodies[0], body)
		}
	}
}

// TC-002-5 (AC-002-3): atur kuantitas, ulang (idempoten), hapus.
func TestTC002_5_SetQuantityIdempotentAndRemove(t *testing.T) {
	e := newEnv(t)
	c := e.newCart(t)
	p := e.product(t, "P-001", 150000, true)
	for range 2 {
		rec := e.set(t, c, p, 3)
		got := decodeCart(t, rec)
		if rec.Code != http.StatusOK || len(got.Items) != 1 || got.Items[0].Quantity != 3 {
			t.Fatalf("set qty 3: %d %s", rec.Code, rec.Body.String())
		}
	}
	if got := decodeCart(t, e.set(t, c, p, 0)); len(got.Items) != 0 {
		t.Fatalf("qty 0 tidak menghapus item: %+v", got.Items)
	}
}

// TC-002-7 (AC-002-4): kuantitas 1 dan 10 diterima.
func TestTC002_7_QuantityBoundaries(t *testing.T) {
	e := newEnv(t)
	c := e.newCart(t)
	p := e.product(t, "P-001", 1000, true)
	for _, q := range []int{1, 10} {
		if rec := e.set(t, c, p, q); rec.Code != http.StatusOK {
			t.Fatalf("qty %d: %d %s", q, rec.Code, rec.Body.String())
		}
	}
}

// TC-002-8 (AC-002-4): produk tidak ada / nonaktif → 404, keranjang tidak berubah.
func TestTC002_8_UnknownOrInactiveProduct(t *testing.T) {
	e := newEnv(t)
	c := e.newCart(t)
	inactive := e.product(t, "P-900", 1000, false)
	for _, p := range []string{"0b9a4f3e-8a2c-4d1e-9f00-1234567890ab", inactive} {
		rec := e.set(t, c, p, 1)
		if rec.Code != http.StatusNotFound || errCode(t, rec) != "PRODUCT_NOT_FOUND" {
			t.Fatalf("produk %s: %d %s", p, rec.Code, rec.Body.String())
		}
	}
	if got := decodeCart(t, e.req(t, http.MethodGet, "/v1/carts/"+c.ID, c.Token, "")); len(got.Items) != 0 {
		t.Fatalf("keranjang berubah: %+v", got.Items)
	}
}

// TC-002-9 (AC-002-4): produk ke-21 ditolak; mengubah produk yang sudah ada tetap boleh.
func TestTC002_9_ItemLimit(t *testing.T) {
	e := newEnv(t)
	c := e.newCart(t)
	var ps []string
	for i := 1; i <= 21; i++ {
		ps = append(ps, e.product(t, fmt.Sprintf("P-%03d", i), 1000, true))
	}
	for _, p := range ps[:20] {
		if rec := e.set(t, c, p, 1); rec.Code != http.StatusOK {
			t.Fatalf("tambah: %d %s", rec.Code, rec.Body.String())
		}
	}
	if rec := e.set(t, c, ps[20], 1); rec.Code != http.StatusConflict || errCode(t, rec) != "CART_LIMIT_EXCEEDED" {
		t.Fatalf("produk ke-21: %d %s", rec.Code, rec.Body.String())
	}
	if rec := e.set(t, c, ps[4], 5); rec.Code != http.StatusOK {
		t.Fatalf("ubah produk ke-5: %d %s", rec.Code, rec.Body.String())
	}
}

// TC-002-10 (AC-002-5): total mengikuti harga saat ini.
func TestTC002_10_TotalFollowsCurrentPrice(t *testing.T) {
	e := newEnv(t)
	c := e.newCart(t)
	a := e.product(t, "P-A", 150000, true)
	b := e.product(t, "P-B", 20000, true)
	e.set(t, c, a, 2)
	got := decodeCart(t, e.set(t, c, b, 1))
	if got.Total.Amount != 320000 {
		t.Fatalf("total = %d, want 320000", got.Total.Amount)
	}
	if _, err := e.pool.Exec(context.Background(), "UPDATE products SET price_amount = 160000 WHERE id = $1", a); err != nil {
		t.Fatal(err)
	}
	got = decodeCart(t, e.req(t, http.MethodGet, "/v1/carts/"+c.ID, c.Token, ""))
	if got.Total.Amount != 340000 {
		t.Fatalf("total setelah harga naik = %d, want 340000", got.Total.Amount)
	}
	for _, it := range got.Items {
		if it.ProductID == a && (it.UnitPrice.Amount != 160000 || it.Subtotal.Amount != 320000) {
			t.Fatalf("item A = %+v", it)
		}
	}
}

// AC-002-6 (bagian keranjang): keranjang yang sudah checkout tidak bisa diubah.
func TestCheckedOutCartIsLocked(t *testing.T) {
	e := newEnv(t)
	c := e.newCart(t)
	p := e.product(t, "P-001", 1000, true)
	if _, err := e.pool.Exec(context.Background(), "UPDATE carts SET status = 'CHECKED_OUT' WHERE id = $1", c.ID); err != nil {
		t.Fatal(err)
	}
	if rec := e.set(t, c, p, 1); rec.Code != http.StatusConflict || errCode(t, rec) != "CART_CHECKED_OUT" {
		t.Fatalf("ubah keranjang checkout: %d %s", rec.Code, rec.Body.String())
	}
}
