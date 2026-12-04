package cart

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const (
	cartID    = "0b9a4f3e-8a2c-4d1e-9f00-1234567890ab"
	productID = "1c9a4f3e-8a2c-4d1e-9f00-1234567890ab"
)

var goodToken = strings.Repeat("A", 43)

type fakeStore struct {
	authCalls, setCalls int
	authErr             error
}

func (f *fakeStore) Create(context.Context, []byte) (string, error) { return cartID, nil }
func (f *fakeStore) Authorize(_ context.Context, _, token string) error {
	f.authCalls++
	if token != goodToken {
		return ErrNotFound
	}
	return f.authErr
}
func (f *fakeStore) Get(context.Context, string) (Cart, error) {
	return Cart{ID: cartID, Status: StatusOpen}, nil
}
func (f *fakeStore) SetItem(context.Context, string, string, int) error { f.setCalls++; return nil }

func do(t *testing.T, s Store, method, target, auth, body string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	NewHandler(s).Register(mux)
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

type errBody struct {
	Error struct {
		Code   string   `json:"code"`
		Fields []string `json:"fields"`
	} `json:"error"`
}

func parseErr(t *testing.T, rec *httptest.ResponseRecorder) errBody {
	t.Helper()
	var b errBody
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
		t.Fatalf("body bukan JSON error: %q", rec.Body.String())
	}
	return b
}

// TC-002-4 (AC-002-2): header Authorization yang salah → 404 seragam tanpa memeriksa store.
func TestTC002_4_BadAuthorizationHeader(t *testing.T) {
	for _, auth := range []string{"", "Basic " + goodToken, "Bearer ", "Bearer " + strings.Repeat("A", 1<<16)} {
		store := &fakeStore{}
		rec := do(t, store, http.MethodGet, "/v1/carts/"+cartID, auth, "")
		if rec.Code != http.StatusNotFound || parseErr(t, rec).Error.Code != "CART_NOT_FOUND" {
			t.Fatalf("auth %q: %d %s", auth[:min(len(auth), 12)], rec.Code, rec.Body.String())
		}
		if store.authCalls != 0 {
			t.Fatalf("auth %q: store dipanggil", auth[:min(len(auth), 12)])
		}
	}
}

// TC-002-6 (AC-002-4): kuantitas di luar batas ditolak dengan daftar field, store tidak diubah.
func TestTC002_6_QuantityValidation(t *testing.T) {
	bodies := []string{`{"quantity":-1}`, `{"quantity":11}`, `{"quantity":1.5}`, `{"quantity":"3"}`, `{}`, `{"quantity":3,"price":1}`, ``}
	for _, body := range bodies {
		store := &fakeStore{}
		rec := do(t, store, http.MethodPut, "/v1/carts/"+cartID+"/items/"+productID, "Bearer "+goodToken, body)
		if rec.Code != http.StatusBadRequest || parseErr(t, rec).Error.Code != "VALIDATION_ERROR" {
			t.Fatalf("body %s: %d %s", body, rec.Code, rec.Body.String())
		}
		if store.setCalls != 0 {
			t.Fatalf("body %s: SetItem dipanggil", body)
		}
	}
	rec := do(t, &fakeStore{}, http.MethodPut, "/v1/carts/"+cartID+"/items/"+productID, "Bearer "+goodToken, `{"quantity":11}`)
	if f := parseErr(t, rec).Error.Fields; len(f) != 1 || f[0] != "quantity" {
		t.Fatalf("fields = %v, want [quantity]", f)
	}
}

func TestInvalidIDsRejected(t *testing.T) {
	for _, target := range []string{"/v1/carts/abc", "/v1/carts/" + cartID + "/items/abc"} {
		method := http.MethodGet
		body := ""
		if strings.Contains(target, "/items/") {
			method, body = http.MethodPut, `{"quantity":1}`
		}
		store := &fakeStore{}
		rec := do(t, store, method, target, "Bearer "+goodToken, body)
		if rec.Code != http.StatusBadRequest || store.setCalls != 0 {
			t.Fatalf("%s: %d %s", target, rec.Code, rec.Body.String())
		}
	}
}

type failingStore struct{ fakeStore }

func (failingStore) Create(context.Context, []byte) (string, error) {
	return "", errors.New("db: connection refused at 10.0.0.5")
}
func (failingStore) Get(context.Context, string) (Cart, error) {
	return Cart{}, errors.New("db: connection refused at 10.0.0.5")
}

func TestStoreFailureIsInternalWithoutDetails(t *testing.T) {
	for _, c := range []struct{ method, target string }{
		{http.MethodPost, "/v1/carts"},
		{http.MethodGet, "/v1/carts/" + cartID},
	} {
		rec := do(t, &failingStore{}, c.method, c.target, "Bearer "+goodToken, "")
		if rec.Code != http.StatusInternalServerError || parseErr(t, rec).Error.Code != "INTERNAL" || strings.Contains(rec.Body.String(), "10.0.0.5") {
			t.Fatalf("%s %s: %d %s", c.method, c.target, rec.Code, rec.Body.String())
		}
	}
}
