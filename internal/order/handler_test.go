package order

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/yswijaya0106/pilot-project/internal/platform/apperr"
)

const testCartID = "0b9a4f3e-8a2c-4d1e-9f00-1234567890ab"

type fakeCheckout struct{ calls int }

func (f *fakeCheckout) Checkout(context.Context, string, string, string, CheckoutInput) (Result, error) {
	f.calls++
	return Result{Body: []byte(`{}`)}, nil
}

func (f *fakeCheckout) Get(context.Context, string, string) (Detail, error) {
	f.calls++
	return Detail{}, ErrOrderNotFound
}

func post(t *testing.T, svc Checkouter, key, auth, body string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	NewHandler(svc, prometheus.NewRegistry()).Register(mux)
	req := httptest.NewRequest(http.MethodPost, "/v1/carts/"+testCartID+"/checkout", strings.NewReader(body))
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

const goodBody = `{"customer":{"name":"Budi Uji","email":"budi.uji@example.test","phone":"+6281200000001"},"shipping_address":"Jl. Contoh No. 1, Jakarta"}`

var goodAuth = "Bearer " + strings.Repeat("A", 43)

type errResp struct {
	Error struct {
		Code    string   `json:"code"`
		Message string   `json:"message"`
		Fields  []string `json:"fields"`
	} `json:"error"`
}

func parse(t *testing.T, rec *httptest.ResponseRecorder) errResp {
	t.Helper()
	var e errResp
	_ = json.Unmarshal(rec.Body.Bytes(), &e)
	return e
}

func TestHandlerRejectsBeforeService(t *testing.T) {
	cases := map[string]struct {
		key, auth, body string
		status          int
		code            string
	}{
		"tanpa key":         {"", goodAuth, goodBody, 400, "VALIDATION_ERROR"},
		"key 7 karakter":    {"abcdefg", goodAuth, goodBody, 400, "VALIDATION_ERROR"},
		"tanpa token":       {"key-12345", "", goodBody, 404, "CART_NOT_FOUND"},
		"body tidak valid":  {"key-12345", goodAuth, `{"customer":1}`, 400, "VALIDATION_ERROR"},
		"field tak dikenal": {"key-12345", goodAuth, `{"customer":{"name":"x","email":"x@y.z","phone":"081234567"},"shipping_address":"Jl. Contoh No. 1","total":1}`, 400, "VALIDATION_ERROR"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			svc := &fakeCheckout{}
			rec := post(t, svc, c.key, c.auth, c.body)
			if rec.Code != c.status || parse(t, rec).Error.Code != c.code || svc.calls != 0 {
				t.Fatalf("%d %s (service dipanggil %d kali)", rec.Code, rec.Body.String(), svc.calls)
			}
		})
	}
}

// TC-002-22 (AC-002-11): error validasi menyebut field, bukan nilainya.
func TestValidationErrorDoesNotEchoValues(t *testing.T) {
	body := `{"customer":{"name":"Budi Uji","email":"rahasia-tanpa-at","phone":"+15550000000"},"shipping_address":"Jl. Contoh No. 1, Jakarta"}`
	rec := post(t, &fakeCheckout{}, "key-12345", goodAuth, body)
	e := parse(t, rec)
	if rec.Code != 400 || len(e.Error.Fields) != 2 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "rahasia-tanpa-at") || strings.Contains(rec.Body.String(), "5550000000") {
		t.Fatalf("respons memuat nilai input: %s", rec.Body.String())
	}
}

func TestClassifyMapsEveryDomainError(t *testing.T) {
	cases := map[error]string{
		&OutOfStockError{Shortages: []Shortage{{ProductID: "p", Requested: 2, Available: 1}}}: "OUT_OF_STOCK",
		ErrCartNotFound: "CART_NOT_FOUND",
		ErrCheckedOut:   "CART_CHECKED_OUT",
		ErrInProgress:   "REQUEST_IN_PROGRESS",
		ErrKeyReused:    "IDEMPOTENCY_KEY_REUSED",
		ErrEmptyCart:    "VALIDATION_ERROR",
		ErrLockTimeout:  "UNAVAILABLE",
	}
	for in, want := range cases {
		_, got := classify(in)
		var ae *apperr.Error
		if !errors.As(got, &ae) || string(ae.Code) != want {
			t.Errorf("classify(%v) = %v, want %s", in, got, want)
		}
	}
	if (&OutOfStockError{Shortages: make([]Shortage, 2)}).Error() == "" {
		t.Error("OutOfStockError.Error kosong")
	}
}

func TestGetOrderRejectsBeforeService(t *testing.T) {
	cases := map[string]struct {
		target, auth string
		status       int
		code         string
	}{
		"id bukan UUID": {"/v1/orders/abc", goodAuth, 400, "VALIDATION_ERROR"},
		"tanpa token":   {"/v1/orders/" + testCartID, "", 404, "ORDER_NOT_FOUND"},
		"skema Basic":   {"/v1/orders/" + testCartID, "Basic x", 404, "ORDER_NOT_FOUND"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			svc := &fakeCheckout{}
			mux := http.NewServeMux()
			NewHandler(svc, prometheus.NewRegistry()).Register(mux)
			req := httptest.NewRequest(http.MethodGet, c.target, nil)
			if c.auth != "" {
				req.Header.Set("Authorization", c.auth)
			}
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != c.status || parse(t, rec).Error.Code != c.code || svc.calls != 0 {
				t.Fatalf("%d %s (service dipanggil %d kali)", rec.Code, rec.Body.String(), svc.calls)
			}
		})
	}
}
