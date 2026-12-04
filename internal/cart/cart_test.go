package cart

import (
	"crypto/sha256"
	"regexp"
	"testing"
)

var tokenFormat = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// TC-002-1, TC-002-2 (AC-002-1): token 256-bit base64url, unik, dan hash-nya SHA-256.
func TestNewToken(t *testing.T) {
	seen := map[string]bool{}
	for range 1000 {
		tok, hash, err := NewToken()
		if err != nil {
			t.Fatal(err)
		}
		if !tokenFormat.MatchString(tok) {
			t.Fatalf("token %q bukan 43 karakter base64url", tok)
		}
		if seen[tok] {
			t.Fatalf("token duplikat: %q", tok)
		}
		seen[tok] = true
		want := sha256.Sum256([]byte(tok))
		if string(hash) != string(want[:]) || string(HashToken(tok)) != string(want[:]) {
			t.Fatal("hash bukan SHA-256 token")
		}
	}
}

func TestTokenMatches(t *testing.T) {
	tok, hash, _ := NewToken()
	other, _, _ := NewToken()
	if len(hash) != 32 {
		t.Fatalf("hash %d byte, want 32", len(hash))
	}
	if !TokenMatches(hash, tok) {
		t.Fatal("token yang benar ditolak")
	}
	for name, c := range map[string]struct {
		hash  []byte
		token string
	}{
		"token lain":       {hash, other},
		"token kosong":     {hash, ""},
		"hash kosong":      {nil, tok},
		"hash terpotong":   {hash[:16], tok},
		"token huruf beda": {hash, tok[:42] + "x"},
	} {
		if TokenMatches(c.hash, c.token) {
			t.Errorf("%s: diterima", name)
		}
	}
}

func TestTotals(t *testing.T) {
	c := Cart{Items: []Item{{Quantity: 2, UnitPrice: 150000}, {Quantity: 1, UnitPrice: 20000}}}
	if c.Items[0].Subtotal() != 300000 || c.Total() != 320000 {
		t.Fatalf("subtotal %d total %d, want 300000 dan 320000", c.Items[0].Subtotal(), c.Total())
	}
	if (Cart{}).Total() != 0 {
		t.Fatal("total keranjang kosong bukan 0")
	}
}
