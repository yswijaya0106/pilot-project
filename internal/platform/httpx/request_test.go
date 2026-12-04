package httpx

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yswijaya0106/pilot-project/internal/platform/apperr"
)

type sample struct {
	Quantity int    `json:"quantity"`
	Name     string `json:"name"`
}

func decode(body string) (sample, error) {
	var s sample
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	err := DecodeJSON(httptest.NewRecorder(), req, &s)
	return s, err
}

func TestDecodeJSON_Valid(t *testing.T) {
	s, err := decode(`{"quantity":3,"name":"x"}`)
	if err != nil || s.Quantity != 3 || s.Name != "x" {
		t.Fatalf("decode = %+v, %v", s, err)
	}
}

// TC-002-31 (keamanan) dan TC-002-6: body tidak valid ditolak sebagai VALIDATION_ERROR tanpa menyebut isinya.
func TestTC002_31_DecodeJSONRejectsInvalidBodies(t *testing.T) {
	big := `{"name":"` + strings.Repeat("a", MaxBodyBytes+1024) + `"}`
	cases := map[string]string{
		"kosong":            "",
		"bukan JSON":        "quantity=3",
		"field tak dikenal": `{"quantity":3,"price":1}`,
		"tipe salah":        `{"quantity":"3"}`,
		"dua objek":         `{"quantity":3}{"quantity":4}`,
		"melebihi 16 KB":    big,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := decode(body)
			var ae *apperr.Error
			if !errors.As(err, &ae) || ae.Code != apperr.Validation {
				t.Fatalf("err = %v, want VALIDATION_ERROR", err)
			}
			if strings.Contains(ae.Message, "aaaa") {
				t.Fatalf("pesan memuat isi body: %q", ae.Message)
			}
		})
	}
}

// TC-002-4 (AC-002-2): header Authorization yang salah tidak menghasilkan token.
func TestTC002_4_BearerToken(t *testing.T) {
	valid := strings.Repeat("A", 43)
	cases := map[string]struct {
		header string
		want   string
		ok     bool
	}{
		"valid":           {"Bearer " + valid, valid, true},
		"tanpa header":    {"", "", false},
		"skema Basic":     {"Basic " + valid, "", false},
		"Bearer kosong":   {"Bearer ", "", false},
		"huruf kecil":     {"bearer " + valid, valid, true},
		"karakter ilegal": {"Bearer abc$%^&*()", "", false},
		"terlalu panjang": {"Bearer " + strings.Repeat("A", 1<<20), "", false},
		"spasi di token":  {"Bearer abc def", "", false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if c.header != "" {
				req.Header.Set("Authorization", c.header)
			}
			got, ok := BearerToken(req)
			if got != c.want || ok != c.ok {
				t.Fatalf("BearerToken(%q) = %q, %v; want %q, %v", c.header[:min(len(c.header), 20)], got, ok, c.want, c.ok)
			}
		})
	}
}

func TestWriteError_IncludesDetails(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	WriteError(rec, req, apperr.New(apperr.Validation, "input tidak valid").WithDetails("fields", []string{"customer.email"}))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"fields":["customer.email"]`) {
		t.Fatalf("WriteError = %d %s", rec.Code, rec.Body.String())
	}
}
