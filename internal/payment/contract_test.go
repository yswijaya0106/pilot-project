package payment_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/gorillamux"
)

// TC-003-24 (bagian mulai bayar; AC-003-1, -2): respons nyata divalidasi terhadap payment.yaml.
func TestTC003_24_StartPaymentResponsesMatchContract(t *testing.T) {
	ctx := context.Background()
	doc, err := openapi3.NewLoader().LoadFromFile("../../specs/003-pembayaran/contracts/payment.yaml")
	if err != nil {
		t.Fatal(err)
	}
	doc.Servers = openapi3.Servers{{URL: "http://example.test"}}
	router, err := gorillamux.NewRouter(doc)
	if err != nil {
		t.Fatal(err)
	}
	e := newEnv(t)
	p := e.placeOrder(t, "P-1", 150000, 2)
	paid := e.placeOrder(t, "P-2", 1000, 1)
	if _, err := e.pool.Exec(ctx, "UPDATE orders SET status = 'PAID' WHERE id = $1", paid.OrderID); err != nil {
		t.Fatal(err)
	}
	type call struct {
		orderID, token, key string
		want                int
	}
	calls := []call{
		{p.OrderID, p.Token, "pay-key-0001", 201},
		{p.OrderID, p.Token, "pay-key-0001", 201},       // replay
		{p.OrderID, p.Token, "pay-key-0002", 409},       // PAYMENT_IN_PROGRESS
		{paid.OrderID, paid.Token, "pay-key-0003", 409}, // ORDER_NOT_PAYABLE
		{p.OrderID, "", "pay-key-0004", 404},            // tanpa token
		{p.OrderID, p.Token, "checkout-P-1", 422},       // key checkout
		{p.OrderID, p.Token, "x", 400},                  // key tidak sah
	}
	for _, cl := range calls {
		req := httptest.NewRequest(http.MethodPost, "http://example.test/v1/orders/"+cl.orderID+"/payments", strings.NewReader(""))
		if cl.token != "" {
			req.Header.Set("Authorization", "Bearer "+cl.token)
		}
		req.Header.Set("Idempotency-Key", cl.key)
		rec := httptest.NewRecorder()
		e.mux.ServeHTTP(rec, req)
		if rec.Code != cl.want {
			t.Errorf("key %s: status %d, ingin %d (%s)", cl.key, rec.Code, cl.want, rec.Body.String())
		}
		route, params, err := router.FindRoute(req)
		if err != nil {
			t.Fatalf("route tidak ada di kontrak: %v", err)
		}
		in := &openapi3filter.ResponseValidationInput{
			RequestValidationInput: &openapi3filter.RequestValidationInput{Request: req, PathParams: params, Route: route,
				Options: &openapi3filter.Options{ExcludeRequestBody: true, AuthenticationFunc: openapi3filter.NoopAuthenticationFunc}},
			Status: rec.Code,
			Header: rec.Header(),
		}
		in.SetBodyBytes(rec.Body.Bytes())
		if err := openapi3filter.ValidateResponse(ctx, in); err != nil {
			t.Errorf("key %s (%d): respons tidak sesuai kontrak: %v", cl.key, rec.Code, err)
		}
	}
}

// TC-003-24 (bagian webhook; AC-003-3): respons webhook 200, 400, 401 divalidasi terhadap payment.yaml.
func TestTC003_24_WebhookResponsesMatchContract(t *testing.T) {
	ctx := context.Background()
	doc, err := openapi3.NewLoader().LoadFromFile("../../specs/003-pembayaran/contracts/payment.yaml")
	if err != nil {
		t.Fatal(err)
	}
	doc.Servers = openapi3.Servers{{URL: "http://example.test"}}
	router, err := gorillamux.NewRouter(doc)
	if err != nil {
		t.Fatal(err)
	}
	e := newEnv(t)
	_, ref := e.pending(t, "A", 1000, 1)
	valid := []byte(`{"event_id":"evt-c1","provider_ref":"` + ref + `","status":"PAID","amount":1000,"currency":"IDR"}`)
	cases := []struct {
		body []byte
		sig  string
		want int
	}{
		{valid, "", 200},
		{valid, "", 200}, // duplikat
		{valid, strings.Repeat("0", 64), 401},
		{[]byte(`{"event_id":"evt-c2"}`), "", 400},
	}
	for i, c := range cases {
		rec := e.hook(c.body, c.sig, ctx)
		if rec.Code != c.want {
			t.Errorf("kasus %d: %d, ingin %d (%s)", i, rec.Code, c.want, rec.Body.String())
		}
		req := httptest.NewRequest(http.MethodPost, "http://example.test/v1/webhooks/fakepay", nil)
		route, params, err := router.FindRoute(req)
		if err != nil {
			t.Fatalf("route tidak ada di kontrak: %v", err)
		}
		in := &openapi3filter.ResponseValidationInput{
			RequestValidationInput: &openapi3filter.RequestValidationInput{Request: req, PathParams: params, Route: route,
				Options: &openapi3filter.Options{ExcludeRequestBody: true, AuthenticationFunc: openapi3filter.NoopAuthenticationFunc}},
			Status: rec.Code,
			Header: rec.Header(),
		}
		in.SetBodyBytes(rec.Body.Bytes())
		if err := openapi3filter.ValidateResponse(ctx, in); err != nil {
			t.Errorf("kasus %d (%d): respons tidak sesuai kontrak: %v", i, rec.Code, err)
		}
	}
}
