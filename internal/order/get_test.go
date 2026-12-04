package order_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/gorillamux"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/yswijaya0106/pilot-project/internal/cart"
	"github.com/yswijaya0106/pilot-project/internal/order"
	"github.com/yswijaya0106/pilot-project/internal/platform/db/dbtest"
	"github.com/yswijaya0106/pilot-project/internal/platform/httpx"
	"github.com/yswijaya0106/pilot-project/internal/platform/logging"
)

func (e env) checkedOut(t *testing.T) (cartRef, orderJSON) {
	t.Helper()
	a := e.product(t, "P-A", 150000, 5)
	c := e.cartWith(t, map[string]int{a: 2})
	rec := e.checkout(c, "checkout-0001", body)
	var o orderJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &o); err != nil || rec.Code != http.StatusCreated {
		t.Fatalf("checkout: %d %s", rec.Code, rec.Body.String())
	}
	return c, o
}

// TC-002-27 (AC-002-14): GET order dengan token yang benar memuat ringkasan dan data pelanggan.
func TestTC002_27_GetOrderWithToken(t *testing.T) {
	e := newEnv(t)
	c, o := e.checkedOut(t)
	rec := e.do(http.MethodGet, "/v1/orders/"+o.ID, c.Token, "", "")
	var got struct {
		orderJSON
		Customer        order.Customer `json:"customer"`
		ShippingAddress string         `json:"shipping_address"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("GET order: %d %s", rec.Code, rec.Body.String())
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store (respons memuat data pribadi)", cc)
	}
	if got.ID != o.ID || got.Status != "PENDING_PAYMENT" || got.Total.Amount != 300000 || len(got.Items) != 1 ||
		!got.ExpiresAt.Equal(o.ExpiresAt) {
		t.Fatalf("order = %+v", got.orderJSON)
	}
	assertCustomer(t, got.Customer, got.ShippingAddress)
}

func assertCustomer(t *testing.T, c order.Customer, address string) {
	t.Helper()
	if c != (order.Customer{Name: "Budi Uji", Email: "budi.uji@example.test", Phone: "+6281200000001"}) ||
		address != "Jl. Contoh No. 1, Jakarta" {
		t.Fatal("data pelanggan tidak sesuai checkout")
	}
}

// TC-002-28 (AC-002-14): tanpa token, token keranjang lain, order tidak ada → 404 identik.
func TestTC002_28_GetOrderUniformNotFound(t *testing.T) {
	e := newEnv(t)
	_, o := e.checkedOut(t)
	other := e.cartWith(t, nil)
	var bodies []string
	for _, c := range []struct{ id, token string }{
		{o.ID, ""}, {o.ID, other.Token}, {o.ID, strings.Repeat("x", 43)}, {"0b9a4f3e-8a2c-4d1e-9f00-1234567890ab", other.Token},
	} {
		rec := e.do(http.MethodGet, "/v1/orders/"+c.id, c.token, "", "")
		if rec.Code != http.StatusNotFound || errCode(rec) != "ORDER_NOT_FOUND" {
			t.Fatalf("%+v: %d %s", c, rec.Code, rec.Body.String())
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
			t.Fatalf("%+v: Cache-Control = %q, want no-store (header 404 seragam dengan 200)", c, cc)
		}
		bodies = append(bodies, rec.Body.String())
	}
	for _, b := range bodies[1:] {
		if b != bodies[0] {
			t.Fatalf("404 tidak identik: %q vs %q", bodies[0], b)
		}
	}
}

// TC-002-24 (AC-002-12): data pribadi dan token tidak muncul di log pada jalur sukses maupun gagal.
func TestTC002_24_NoPersonalDataInLogs(t *testing.T) {
	var logs bytes.Buffer
	logger, err := logging.New(&logs, "debug", "pilot-order", "test", "test")
	if err != nil {
		t.Fatal(err)
	}
	pool := dbtest.New(t)
	mux := http.NewServeMux()
	carts := cart.NewRepository(pool)
	cart.NewHandler(carts).Register(mux)
	order.NewHandler(order.NewService(pool, carts), prometheus.NewRegistry()).Register(mux)
	e := env{pool: pool, mux: nil}
	handler := httpx.Chain(mux, httpx.Options{Logger: logger, Timeout: 2 * time.Second, Registry: prometheus.NewRegistry()})
	e.mux = http.NewServeMux()
	e.mux.Handle("/", handler)

	a, b := e.product(t, "P-A", 1000, 5), e.product(t, "P-B", 1000, 0)
	ok := e.cartWith(t, map[string]int{a: 1})
	short := e.cartWith(t, map[string]int{b: 1})
	var o orderJSON
	_ = json.Unmarshal(e.checkout(ok, "checkout-0001", body).Body.Bytes(), &o)
	e.checkout(ok, "checkout-0001", body)                                                             // replay
	e.checkout(ok, "checkout-0001", strings.Replace(body, "Jl. Contoh No. 1", "Jl. Contoh No. 9", 1)) // 422
	e.checkout(short, "checkout-0002", body)                                                          // stok kurang
	e.checkout(short, "checkout-0003", strings.Replace(body, "budi.uji@example.test", "Budi Uji <budi.uji@example.test>", 1))
	if rec := e.do(http.MethodGet, "/v1/orders/"+o.ID, ok.Token, "", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Budi Uji") {
		t.Fatalf("GET order pemegang token tidak sukses; jalur data pribadi tidak teruji: %d %s", rec.Code, rec.Body.String())
	}
	if rec := e.do(http.MethodGet, "/v1/orders/"+o.ID, short.Token, "", ""); rec.Code != http.StatusNotFound || errCode(rec) != "ORDER_NOT_FOUND" {
		t.Fatalf("GET order token lain: %d %s", rec.Code, rec.Body.String())
	}
	slog.New(slog.NewJSONHandler(&logs, nil)).Info("checkout input", "input", order.CheckoutInput{ShippingAddress: "Jl. Contoh No. 1, Jakarta"})

	out := logs.String()
	assertLogComplete(t, out)
	for _, secret := range []string{"Budi", "example.test", "6281200000001", "Contoh", ok.Token, short.Token} {
		if strings.Contains(out, secret) {
			t.Fatalf("log memuat %q", secret)
		}
	}
}

// TC-002-29 (AC-002-6, -7, -14): respons checkout dan order sesuai cart-order.yaml.
func TestTC002_29_OrderResponsesMatchContract(t *testing.T) {
	ctx := context.Background()
	doc, err := openapi3.NewLoader().LoadFromFile("../../specs/002-keranjang-checkout/contracts/cart-order.yaml")
	if err != nil {
		t.Fatal(err)
	}
	doc.Servers = openapi3.Servers{{URL: "http://example.test"}}
	router, err := gorillamux.NewRouter(doc)
	if err != nil {
		t.Fatal(err)
	}
	e := newEnv(t)
	c, o := e.checkedOut(t)
	b := e.product(t, "P-B", 1000, 0)
	short := e.cartWith(t, map[string]int{b: 1})

	type call struct{ method, path, token, key, payload string }
	calls := []call{
		{http.MethodPost, "/v1/carts/" + c.ID + "/checkout", c.Token, "checkout-0001", body},                                       // 201 replay
		{http.MethodPost, "/v1/carts/" + c.ID + "/checkout", c.Token, "checkout-0001", strings.Replace(body, "No. 1", "No. 2", 1)}, // 422
		{http.MethodPost, "/v1/carts/" + short.ID + "/checkout", short.Token, "checkout-0009", body},                               // 409 OUT_OF_STOCK
		{http.MethodPost, "/v1/carts/" + short.ID + "/checkout", short.Token, "checkout-0009", `{"customer":{}}`},                  // 400
		{http.MethodGet, "/v1/orders/" + o.ID, c.Token, "", ""},                                                                    // 200
		{http.MethodGet, "/v1/orders/" + o.ID, short.Token, "", ""},                                                                // 404
	}
	for _, cl := range calls {
		req := httptest.NewRequest(cl.method, "http://example.test"+cl.path, strings.NewReader(cl.payload))
		req.Header.Set("Authorization", "Bearer "+cl.token)
		if cl.key != "" {
			req.Header.Set("Idempotency-Key", cl.key)
		}
		rec := httptest.NewRecorder()
		e.mux.ServeHTTP(rec, req)
		route, params, err := router.FindRoute(req)
		if err != nil {
			t.Fatalf("%s %s: %v", cl.method, cl.path, err)
		}
		in := &openapi3filter.ResponseValidationInput{
			RequestValidationInput: &openapi3filter.RequestValidationInput{Request: req, PathParams: params, Route: route,
				Options: &openapi3filter.Options{ExcludeRequestBody: true, AuthenticationFunc: openapi3filter.NoopAuthenticationFunc}},
			Status: rec.Code,
			Header: rec.Header(),
		}
		in.SetBodyBytes(rec.Body.Bytes())
		if err := openapi3filter.ValidateResponse(ctx, in); err != nil {
			t.Errorf("%s %s (%d): tidak sesuai kontrak: %v", cl.method, cl.path, rec.Code, err)
		}
	}
}

// assertLogComplete memastikan semua jalur benar-benar tercatat, agar pemindaian data pribadi bermakna:
// 11 request (2 keranjang × buat + isi, 5 checkout, 2 GET order), 2 di antaranya rute GET order.
func assertLogComplete(t *testing.T, out string) {
	t.Helper()
	if !strings.Contains(out, `"msg":"order created"`) || strings.Count(out, `"msg":"http request"`) != 11 ||
		strings.Count(out, `"http.route":"/v1/orders/{id}"`) != 2 {
		t.Fatalf("log tidak lengkap; pemindaian tidak bermakna: %s", out)
	}
}
