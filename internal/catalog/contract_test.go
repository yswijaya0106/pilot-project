package catalog_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/gorillamux"
)

// TC-001-8 (AC-001-5, AC-001-6): respons nyata divalidasi terhadap contracts/catalog.yaml.
func TestTC001_8_ResponsesMatchContract(t *testing.T) {
	ctx := context.Background()
	doc, err := openapi3.NewLoader().LoadFromFile("../../specs/001-katalog-stok/contracts/catalog.yaml")
	if err != nil {
		t.Fatalf("muat kontrak: %v", err)
	}
	if err := doc.Validate(ctx); err != nil {
		t.Fatalf("kontrak tidak valid: %v", err)
	}
	doc.Servers = openapi3.Servers{{URL: "http://example.test"}}
	router, err := gorillamux.NewRouter(doc)
	if err != nil {
		t.Fatal(err)
	}

	e := newEnv(t)
	ids := seed(t, e.pool, 3)
	targets := []string{
		"/v1/products?limit=2",
		"/v1/products/" + ids["P-001"],
		"/v1/products/0b9a4f3e-8a2c-4d1e-9f00-1234567890ab", // 404
		"/v1/products?limit=0",                              // 400
	}
	for _, target := range targets {
		req := httptest.NewRequest(http.MethodGet, "http://example.test"+target, nil)
		rec := httptest.NewRecorder()
		e.mux.ServeHTTP(rec, req)

		route, params, err := router.FindRoute(req)
		if err != nil {
			t.Fatalf("%s: route tidak ada di kontrak: %v", target, err)
		}
		in := &openapi3filter.ResponseValidationInput{
			RequestValidationInput: &openapi3filter.RequestValidationInput{Request: req, PathParams: params, Route: route,
				Options: &openapi3filter.Options{ExcludeRequestBody: true}},
			Status: rec.Code,
			Header: rec.Header(),
		}
		in.SetBodyBytes(rec.Body.Bytes())
		if err := openapi3filter.ValidateResponse(ctx, in); err != nil {
			t.Errorf("%s (%d): respons tidak sesuai kontrak: %v", target, rec.Code, err)
		}
	}
}
