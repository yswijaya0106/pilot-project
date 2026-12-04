package catalog

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

// TC-001-11 (AC-001-7): rumus stok tersedia pada nilai batas.
func TestTC001_11_AvailableStock(t *testing.T) {
	cases := []struct{ onHand, reserved, want int }{
		{5, 2, 3}, {2, 2, 0}, {0, 0, 0}, {1, 3, 0},
	}
	for _, c := range cases {
		if got := AvailableStock(c.onHand, c.reserved); got != c.want {
			t.Errorf("AvailableStock(%d, %d) = %d, want %d", c.onHand, c.reserved, got, c.want)
		}
	}
}

func TestCursor_RoundTrip(t *testing.T) {
	in := Cursor{CreatedAt: time.Date(2026, 12, 4, 3, 15, 22, 123456000, time.UTC), ID: "0b9a4f3e-8a2c-4d1e-9f00-1234567890ab"}
	out, err := DecodeCursor(EncodeCursor(in))
	if err != nil {
		t.Fatalf("DecodeCursor: %v", err)
	}
	if !out.CreatedAt.Equal(in.CreatedAt) || out.ID != in.ID {
		t.Fatalf("round trip = %+v, want %+v", out, in)
	}
}

// TC-001-5 (AC-001-3): cursor tidak valid ditolak.
func TestTC001_5_DecodeCursorRejectsInvalid(t *testing.T) {
	b64 := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	cases := map[string]string{
		"kosong":          "",
		"bukan base64":    "!!!",
		"JSON rusak":      b64(`{"t":`),
		"tanpa waktu":     b64(`{"i":"0b9a4f3e-8a2c-4d1e-9f00-1234567890ab"}`),
		"ID bukan UUID":   b64(`{"t":"2026-12-04T03:15:22Z","i":"1 OR 1=1"}`),
		"waktu tidak sah": b64(`{"t":"kemarin","i":"0b9a4f3e-8a2c-4d1e-9f00-1234567890ab"}`),
		"terlalu panjang": strings.Repeat("a", 201),
	}
	for name, s := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := DecodeCursor(s); err == nil {
				t.Fatalf("DecodeCursor(%q) error = nil", s)
			}
		})
	}
}

func TestValidID(t *testing.T) {
	for _, ok := range []string{"0b9a4f3e-8a2c-4d1e-9f00-1234567890ab", "0B9A4F3E-8A2C-4D1E-9F00-1234567890AB"} {
		if !ValidID(ok) {
			t.Errorf("ValidID(%q) = false", ok)
		}
	}
	for _, bad := range []string{"", "abc", "123", "0b9a4f3e8a2c4d1e9f001234567890ab", "0b9a4f3e-8a2c-4d1e-9f00-1234567890ag", "' OR 1=1 --"} {
		if ValidID(bad) {
			t.Errorf("ValidID(%q) = true", bad)
		}
	}
}
