package catalog_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/yswijaya0106/pilot-project/internal/catalog"
	"github.com/yswijaya0106/pilot-project/internal/platform/db/dbtest"
)

// countingDB menghitung query yang dijalankan repository (TC-001-12).
type countingDB struct {
	pool *pgxpool.Pool
	n    atomic.Int64
}

func (c *countingDB) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	c.n.Add(1)
	return c.pool.Query(ctx, sql, args...)
}

func (c *countingDB) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	c.n.Add(1)
	return c.pool.QueryRow(ctx, sql, args...)
}

func (c *countingDB) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	c.n.Add(1)
	return c.pool.Exec(ctx, sql, args...)
}

var base = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

// seed membuat n produk aktif P-001..P-n; produk ke-i dibuat i detik setelah base. Mengembalikan ID per SKU.
func seed(t *testing.T, pool *pgxpool.Pool, n int) map[string]string {
	t.Helper()
	ids := map[string]string{}
	for i := 1; i <= n; i++ {
		sku := fmt.Sprintf("P-%03d", i)
		ids[sku] = insertProduct(t, pool, sku, true, base.Add(time.Duration(i)*time.Second), 10, i%3)
	}
	return ids
}

func insertProduct(t *testing.T, pool *pgxpool.Pool, sku string, active bool, created time.Time, onHand, reserved int) string {
	t.Helper()
	ctx := context.Background()
	var id string
	err := pool.QueryRow(ctx, `INSERT INTO products (sku, name, description, price_amount, active, created_at)
		VALUES ($1, $2, 'Produk sintetis', 150000, $3, $4) RETURNING id`, sku, "Produk "+sku, active, created).Scan(&id)
	if err != nil {
		t.Fatalf("insert %s: %v", sku, err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO stock (product_id, on_hand, reserved) VALUES ($1, $2, $3)", id, onHand, reserved); err != nil {
		t.Fatalf("insert stok %s: %v", sku, err)
	}
	return id
}

type page struct {
	Items []struct {
		ID             string `json:"id"`
		SKU            string `json:"sku"`
		AvailableStock int    `json:"available_stock"`
	} `json:"items"`
	NextCursor *string `json:"next_cursor"`
}

type env struct {
	pool *pgxpool.Pool
	db   *countingDB
	mux  *http.ServeMux
}

func newEnv(t *testing.T) env {
	t.Helper()
	pool := dbtest.New(t)
	cdb := &countingDB{pool: pool}
	mux := http.NewServeMux()
	catalog.NewHandler(catalog.NewRepository(cdb)).Register(mux)
	return env{pool: pool, db: cdb, mux: mux}
}

func (e env) get(t *testing.T, target string) (*httptest.ResponseRecorder, page) {
	t.Helper()
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	var p page
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
			t.Fatalf("%s: body bukan JSON halaman: %v", target, err)
		}
	}
	return rec, p
}

// TC-001-1 (AC-001-1): halaman pertama berukuran 10, terbaru dulu, ada next_cursor.
func TestTC001_1_FirstPage(t *testing.T) {
	e := newEnv(t)
	seed(t, e.pool, 25)
	rec, p := e.get(t, "/v1/products?limit=10")
	if rec.Code != http.StatusOK || len(p.Items) != 10 || p.NextCursor == nil {
		t.Fatalf("status %d, %d item, next_cursor %v", rec.Code, len(p.Items), p.NextCursor)
	}
	for i, it := range p.Items {
		if want := fmt.Sprintf("P-%03d", 25-i); it.SKU != want {
			t.Fatalf("item %d = %s, want %s (urut terbaru dulu)", i, it.SKU, want)
		}
	}
}

// TC-001-2 (AC-001-2): paginasi stabil walau ada produk baru di antara panggilan.
func TestTC001_2_StablePagination(t *testing.T) {
	e := newEnv(t)
	seed(t, e.pool, 25)
	seen := map[string]bool{}
	_, p := e.get(t, "/v1/products?limit=10")
	insertProduct(t, e.pool, "P-NEW", true, base.Add(time.Hour), 10, 0)
	pages := 1
	for {
		for _, it := range p.Items {
			if seen[it.SKU] {
				t.Fatalf("duplikat %s", it.SKU)
			}
			seen[it.SKU] = true
		}
		if p.NextCursor == nil {
			break
		}
		_, p = e.get(t, "/v1/products?limit=10&cursor="+*p.NextCursor)
		pages++
	}
	if pages != 3 || len(seen) != 25 || seen["P-NEW"] {
		t.Fatalf("halaman %d, item unik %d, P-NEW muncul %v; want 3 halaman, 25 item, tanpa P-NEW", pages, len(seen), seen["P-NEW"])
	}
}

// TC-001-6 (AC-001-3): tanpa limit dikembalikan 20 item.
func TestTC001_6_DefaultLimit(t *testing.T) {
	e := newEnv(t)
	seed(t, e.pool, 25)
	_, p := e.get(t, "/v1/products")
	if len(p.Items) != 20 || p.NextCursor == nil {
		t.Fatalf("%d item, next_cursor %v; want 20 item dan cursor", len(p.Items), p.NextCursor)
	}
}

// TC-001-7 (AC-001-4): produk nonaktif tidak tampil, walau paling baru.
func TestTC001_7_InactiveExcluded(t *testing.T) {
	e := newEnv(t)
	seed(t, e.pool, 5)
	insertProduct(t, e.pool, "P-900", false, base.Add(time.Hour), 10, 0)
	_, p := e.get(t, "/v1/products?limit=100")
	if len(p.Items) != 5 {
		t.Fatalf("%d item, want 5", len(p.Items))
	}
	for _, it := range p.Items {
		if it.SKU == "P-900" {
			t.Fatal("produk nonaktif P-900 tampil")
		}
	}
	if p.NextCursor != nil {
		t.Fatalf("next_cursor = %q pada halaman terakhir, want null", *p.NextCursor)
	}
}

// TC-001-8 (AC-001-5) dan TC-001-11: detail produk, stok tersedia dari on_hand − reserved.
func TestTC001_8_ProductDetail(t *testing.T) {
	e := newEnv(t)
	id := insertProduct(t, e.pool, "P-001", true, base, 5, 2)
	rec, _ := e.get(t, "/v1/products/"+id)
	var got struct {
		ID    string `json:"id"`
		SKU   string `json:"sku"`
		Price struct {
			Amount   int64  `json:"amount"`
			Currency string `json:"currency"`
		} `json:"price"`
		AvailableStock int `json:"available_stock"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	if got.ID != id || got.SKU != "P-001" || got.Price.Amount != 150000 || got.Price.Currency != "IDR" || got.AvailableStock != 3 {
		t.Fatalf("detail = %+v", got)
	}
}

// TC-001-9 (AC-001-6): produk tidak ada dan produk nonaktif sama-sama 404 dengan pesan yang sama.
func TestTC001_9_NotFound(t *testing.T) {
	e := newEnv(t)
	inactive := insertProduct(t, e.pool, "P-900", false, base, 10, 0)
	recA, _ := e.get(t, "/v1/products/0b9a4f3e-8a2c-4d1e-9f00-1234567890ab")
	recB, _ := e.get(t, "/v1/products/"+inactive)
	for _, rec := range []*httptest.ResponseRecorder{recA, recB} {
		var body struct {
			Error struct{ Code string } `json:"error"`
		}
		if rec.Code != http.StatusNotFound || json.Unmarshal(rec.Body.Bytes(), &body) != nil || body.Error.Code != "PRODUCT_NOT_FOUND" {
			t.Fatalf("status %d body %s, want 404 PRODUCT_NOT_FOUND", rec.Code, rec.Body.String())
		}
	}
	if recA.Body.String() != recB.Body.String() {
		t.Fatalf("respons membedakan tidak ada (%s) dan nonaktif (%s)", recA.Body.String(), recB.Body.String())
	}
}

// TC-001-12 (AC-001-8): ≤ 2 query per request untuk halaman 100 dan untuk detail (target 1).
func TestTC001_12_QueryCount(t *testing.T) {
	e := newEnv(t)
	ids := seed(t, e.pool, 120)
	for _, target := range []string{"/v1/products?limit=100", "/v1/products/" + ids["P-050"]} {
		e.db.n.Store(0)
		rec, _ := e.get(t, target)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d", target, rec.Code)
		}
		if n := e.db.n.Load(); n > 2 {
			t.Fatalf("%s: %d query, want ≤ 2", target, n)
		}
	}
}
