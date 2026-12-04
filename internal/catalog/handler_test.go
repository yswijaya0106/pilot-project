package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
	"time"
)

// fakeStore mencatat panggilan agar test bisa membuktikan input tidak valid tidak pernah sampai ke database.
type fakeStore struct {
	calls     int
	lastLimit int
	lastAfter *Cursor
	products  []Product
	err       error
}

func (f *fakeStore) ListActive(_ context.Context, after *Cursor, limit int) ([]Product, error) {
	f.calls++
	f.lastLimit, f.lastAfter = limit, after
	return f.products, f.err
}

func (f *fakeStore) GetActive(_ context.Context, id string) (Product, error) {
	f.calls++
	if f.err != nil {
		return Product{}, f.err
	}
	for _, p := range f.products {
		if p.ID == id {
			return p, nil
		}
	}
	return Product{}, ErrNotFound
}

func serve(t *testing.T, s Store, target string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	NewHandler(s).Register(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	return rec
}

func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error struct{ Code string } `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body bukan JSON error: %q", rec.Body.String())
	}
	return body.Error.Code
}

func assertRejected(t *testing.T, target string) {
	t.Helper()
	store := &fakeStore{}
	rec := serve(t, store, target)
	if rec.Code != http.StatusBadRequest || errorCode(t, rec) != "VALIDATION_ERROR" {
		t.Fatalf("%s: %d %s, want 400 VALIDATION_ERROR", target, rec.Code, rec.Body.String())
	}
	if store.calls != 0 {
		t.Fatalf("%s: store dipanggil %d kali untuk input tidak valid", target, store.calls)
	}
}

// TC-001-3 (AC-001-3): limit di bawah batas atau bukan angka.
func TestTC001_3_LimitBelowRange(t *testing.T) {
	for _, l := range []string{"0", "-1", "abc", "1.5", ""} {
		assertRejected(t, "/v1/products?limit="+url.QueryEscape(l))
	}
}

// TC-001-4 (AC-001-3): limit 1 dan 100 lolos, 101 ditolak.
func TestTC001_4_LimitBoundaries(t *testing.T) {
	for _, l := range []int{1, 100} {
		store := &fakeStore{}
		rec := serve(t, store, "/v1/products?limit="+strconv.Itoa(l))
		if rec.Code != http.StatusOK || store.lastLimit != l {
			t.Errorf("limit=%d: status %d, limit ke store %d", l, rec.Code, store.lastLimit)
		}
	}
	assertRejected(t, "/v1/products?limit=101")
}

func TestListDefaultLimitIs20(t *testing.T) {
	store := &fakeStore{}
	serve(t, store, "/v1/products")
	if store.lastLimit != 20 {
		t.Fatalf("limit default = %d, want 20", store.lastLimit)
	}
}

// TC-001-5 (AC-001-3): cursor tidak valid ditolak sebelum query.
func TestTC001_5_InvalidCursorRejected(t *testing.T) {
	assertRejected(t, "/v1/products?cursor=!!!")
}

// TC-001-10 (AC-001-6): ID bukan UUID ditolak sebelum query.
func TestTC001_10_InvalidIDRejected(t *testing.T) {
	assertRejected(t, "/v1/products/abc")
	assertRejected(t, "/v1/products/123")
}

// TC-001-18 (AC-001-3, AC-001-6): input berbahaya menghasilkan 400, bukan 500.
func TestTC001_18_MaliciousInput(t *testing.T) {
	payload := url.QueryEscape("' OR 1=1 --\x00\n")
	assertRejected(t, "/v1/products?cursor="+payload)
	assertRejected(t, "/v1/products/"+url.PathEscape("' OR 1=1 --"))
}

func TestListResponseShapeAndNextCursor(t *testing.T) {
	created := time.Date(2026, 12, 4, 3, 0, 0, 0, time.UTC)
	ps := []Product{
		{ID: "0b9a4f3e-8a2c-4d1e-9f00-000000000002", SKU: "P-002", Name: "Teh", PriceAmount: 20000, Currency: "IDR", Available: 3, CreatedAt: created},
		{ID: "0b9a4f3e-8a2c-4d1e-9f00-000000000001", SKU: "P-001", Name: "Kopi", PriceAmount: 150000, Currency: "IDR", Available: 0, CreatedAt: created.Add(-time.Second)},
	}
	// Store mengembalikan limit+1 item bila ada halaman berikutnya.
	store := &fakeStore{products: ps}
	rec := serve(t, store, "/v1/products?limit=1")
	if store.lastLimit != 1 {
		t.Fatalf("limit ke store = %d, want 1", store.lastLimit)
	}
	var body struct {
		Items []struct {
			ID    string `json:"id"`
			Price struct {
				Amount   int64  `json:"amount"`
				Currency string `json:"currency"`
			} `json:"price"`
			AvailableStock int `json:"available_stock"`
		} `json:"items"`
		NextCursor *string `json:"next_cursor"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Items) != 1 || body.Items[0].ID != ps[0].ID || body.Items[0].Price.Amount != 20000 || body.Items[0].Price.Currency != "IDR" {
		t.Fatalf("items = %+v", body.Items)
	}
	if body.NextCursor == nil {
		t.Fatal("next_cursor = null, want cursor karena ada item ke-2")
	}
	c, err := DecodeCursor(*body.NextCursor)
	if err != nil || c.ID != ps[0].ID {
		t.Fatalf("next_cursor menunjuk %+v (err %v), want item terakhir yang dikirim", c, err)
	}
}

func TestStoreFailureIsInternalError(t *testing.T) {
	rec := serve(t, &fakeStore{err: errors.New("koneksi putus")}, "/v1/products")
	if rec.Code != http.StatusInternalServerError || errorCode(t, rec) != "INTERNAL" {
		t.Fatalf("status %d %s, want 500 INTERNAL", rec.Code, rec.Body.String())
	}
}

func TestGetNotFound(t *testing.T) {
	rec := serve(t, &fakeStore{}, "/v1/products/0b9a4f3e-8a2c-4d1e-9f00-1234567890ab")
	if rec.Code != http.StatusNotFound || errorCode(t, rec) != "PRODUCT_NOT_FOUND" {
		t.Fatalf("status %d %s, want 404 PRODUCT_NOT_FOUND", rec.Code, rec.Body.String())
	}
}
