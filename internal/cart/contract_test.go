package cart_test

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

// TC-002-29 (bagian keranjang; AC-002-1, -5): respons nyata divalidasi terhadap cart-order.yaml.
func TestTC002_29_CartResponsesMatchContract(t *testing.T) {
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
	c := e.newCart(t)
	p := e.product(t, "P-001", 150000, true)

	type call struct{ method, path, token, body string }
	calls := []call{
		{http.MethodPost, "/v1/carts", "", ""},
		{http.MethodPut, "/v1/carts/" + c.ID + "/items/" + p, c.Token, `{"quantity":2}`},
		{http.MethodGet, "/v1/carts/" + c.ID, c.Token, ""},
		{http.MethodGet, "/v1/carts/" + c.ID, "", ""},                                     // 404
		{http.MethodPut, "/v1/carts/" + c.ID + "/items/" + p, c.Token, `{"quantity":11}`}, // 400
	}
	for _, cl := range calls {
		req := httptest.NewRequest(cl.method, "http://example.test"+cl.path, strings.NewReader(cl.body))
		if cl.token != "" {
			req.Header.Set("Authorization", "Bearer "+cl.token)
		}
		rec := httptest.NewRecorder()
		e.mux.ServeHTTP(rec, req)
		route, params, err := router.FindRoute(req)
		if err != nil {
			t.Fatalf("%s %s: route tidak ada di kontrak: %v", cl.method, cl.path, err)
		}
		in := &openapi3filter.ResponseValidationInput{
			RequestValidationInput: &openapi3filter.RequestValidationInput{Request: req, PathParams: params, Route: route,
				Options: &openapi3filter.Options{ExcludeRequestBody: true, AuthenticationFunc: openapi3filter.NoopAuthenticationFunc}},
			Status: rec.Code,
			Header: rec.Header(),
		}
		in.SetBodyBytes(rec.Body.Bytes())
		if err := openapi3filter.ValidateResponse(ctx, in); err != nil {
			t.Errorf("%s %s (%d): respons tidak sesuai kontrak: %v", cl.method, cl.path, rec.Code, err)
		}
	}
}
