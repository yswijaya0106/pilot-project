// Package specs_test memvalidasi semua kontrak OpenAPI sejak pertama kali ditulis di fase 3 (pelajaran pilot F15:
// kontrak 001 berisi YAML tidak valid dan baru ketahuan di T4).
package specs_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

func TestAllContractsAreValidOpenAPI(t *testing.T) {
	files, err := filepath.Glob("*/contracts/*.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("tidak ada kontrak ditemukan di specs/*/contracts/")
	}
	for _, f := range files {
		t.Run(f, func(t *testing.T) {
			doc, err := openapi3.NewLoader().LoadFromFile(f)
			if err != nil {
				t.Fatalf("muat: %v", err)
			}
			if err := doc.Validate(context.Background()); err != nil {
				t.Fatalf("tidak valid: %v", err)
			}
		})
	}
}
