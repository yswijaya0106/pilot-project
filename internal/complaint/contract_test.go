package complaint_test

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

// TC-004-24 (AC-004-1..3): respons nyata divalidasi terhadap complaint.yaml.
func TestTC004_24_ResponsesMatchContract(t *testing.T) {
	ctx := context.Background()
	doc, err := openapi3.NewLoader().LoadFromFile("../../specs/004-klasifikasi-keluhan/contracts/complaint.yaml")
	if err != nil {
		t.Fatal(err)
	}
	doc.Servers = openapi3.Servers{{URL: "http://example.test"}}
	router, err := gorillamux.NewRouter(doc)
	if err != nil {
		t.Fatal(err)
	}
	e := newEnv(t)
	p := e.placeOrder(t, "P-1")
	type call struct {
		token, key, payload string
		want                int
	}
	calls := []call{
		{p.Token, "cmp-key-0001", body(msg), 202},
		{p.Token, "cmp-key-0001", body(msg), 202},
		{p.Token, "cmp-key-0001", body(msg + "!"), 422},
		{"", "cmp-key-0002", body(msg), 404},
		{p.Token, "cmp-key-0003", body("pendek"), 400},
	}
	for i := range 4 {
		calls = append(calls, call{p.Token, "cmp-lim-000" + string(rune('0'+i)), body(msg), 202})
	}
	calls = append(calls, call{p.Token, "cmp-lim-0009", body(msg), 429})
	for i, cl := range calls {
		req := httptest.NewRequest(http.MethodPost, "http://example.test/v1/orders/"+p.OrderID+"/complaints", strings.NewReader(cl.payload))
		if cl.token != "" {
			req.Header.Set("Authorization", "Bearer "+cl.token)
		}
		req.Header.Set("Idempotency-Key", cl.key)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		e.mux.ServeHTTP(rec, req)
		if rec.Code != cl.want {
			t.Errorf("kasus %d: %d, ingin %d (%s)", i, rec.Code, cl.want, rec.Body.String())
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
			t.Errorf("kasus %d (%d): respons tidak sesuai kontrak: %v", i, rec.Code, err)
		}
	}
}
