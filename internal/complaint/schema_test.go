package complaint

import (
	"errors"
	"strings"
	"testing"
)

func out(cat, pri string, conf string, sum string) string {
	return `{"kategori":"` + cat + `","prioritas":"` + pri + `","keyakinan":` + conf + `,"ringkasan":"` + sum + `"}`
}

// TC-004-9 (AC-004-5): tabel keputusan keluaran tidak valid → ErrInvalidOutput; kosong/spasi → ErrEmptyOutput.
func TestTC004_9_ParseOutputInvalid(t *testing.T) {
	cases := map[string]string{
		"bukan JSON":       "kategori: PEMBAYARAN",
		"tanpa field":      `{"kategori":"PEMBAYARAN","prioritas":"TINGGI","keyakinan":0.9}`,
		"kategori asing":   out("PENIPUAN", "TINGGI", "0.9", "x"),
		"prioritas asing":  out("PEMBAYARAN", "SEDANG", "0.9", "x"),
		"keyakinan > 1":    out("PEMBAYARAN", "TINGGI", "1.5", "x"),
		"keyakinan < 0":    out("PEMBAYARAN", "TINGGI", "-0.1", "x"),
		"keyakinan string": `{"kategori":"PEMBAYARAN","prioritas":"TINGGI","keyakinan":"0.9","ringkasan":"x"}`,
		"ringkasan 201":    out("PEMBAYARAN", "TINGGI", "0.9", strings.Repeat("a", 201)),
		"ringkasan kosong": out("PEMBAYARAN", "TINGGI", "0.9", ""),
		"field tambahan":   `{"kategori":"PEMBAYARAN","prioritas":"TINGGI","keyakinan":0.9,"ringkasan":"x","catatan":"y"}`,
		"dua objek":        out("PEMBAYARAN", "TINGGI", "0.9", "x") + out("PEMBAYARAN", "TINGGI", "0.9", "x"),
		"key duplikat":     `{"kategori":"LAINNYA","kategori":"PEMBAYARAN","prioritas":"TINGGI","keyakinan":0.9,"ringkasan":"x"}`,
	}
	for name, c := range cases {
		if _, err := ParseOutput(c); !errors.Is(err, ErrInvalidOutput) {
			t.Errorf("%s: err = %v, ingin ErrInvalidOutput", name, err)
		}
	}
	for _, c := range []string{"", "   \n\t "} {
		if _, err := ParseOutput(c); !errors.Is(err, ErrEmptyOutput) {
			t.Errorf("kosong %q: err = %v, ingin ErrEmptyOutput (gagal sementara)", c, err)
		}
	}
	if r, err := ParseOutput(out("PRODUK_RUSAK", "NORMAL", "0.75", strings.Repeat("é", 200))); err != nil || r.Category != "PRODUK_RUSAK" {
		t.Fatalf("200 karakter (bukan byte) harus valid: %+v %v", r, err)
	}
}

// TC-004-8 (AC-004-5): ambang keyakinan 0,6; PII di ringkasan → triase.
func TestTC004_8_DecideThreshold(t *testing.T) {
	ok := Result{Category: "PEMBAYARAN", Priority: "TINGGI", Summary: "pembayaran terpotong dua kali"}
	cases := []struct {
		conf   float64
		sum    string
		status string
		reason string
	}{
		{0.59, ok.Summary, StatusTriage, ReasonLowConfidence},
		{0.60, ok.Summary, StatusClassified, ""},
		{0.95, "hubungi budi.uji@example.test", StatusTriage, ReasonPIIInOutput},
		{0.40, "telp 0812 3456 7890", StatusTriage, ReasonPIIInOutput},
	}
	for _, c := range cases {
		r := ok
		r.Confidence, r.Summary = c.conf, c.sum
		st, reason := Decide(r, cust)
		if st != c.status || reason != c.reason {
			t.Errorf("keyakinan %.2f ringkasan %q: %s/%s, ingin %s/%s", c.conf, c.sum, st, reason, c.status, c.reason)
		}
	}
}
