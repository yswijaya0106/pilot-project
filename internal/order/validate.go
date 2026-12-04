package order

import (
	"crypto/sha256"
	"encoding/json"
	"net/mail"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	keyPattern   = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)
	phonePattern = regexp.MustCompile(`^(\+62|0)[0-9]{8,12}$`)
)

// ValidKey melaporkan apakah idempotency key berformat `[A-Za-z0-9_-]{8,64}`.
func ValidKey(k string) bool { return keyPattern.MatchString(k) }

// Validate mengembalikan nama field yang tidak valid (tanpa nilainya); kosong berarti valid.
func Validate(in CheckoutInput) []string {
	var bad []string
	if !validText(in.Customer.Name, 1, 100) {
		bad = append(bad, "customer.name")
	}
	if !validEmail(in.Customer.Email) {
		bad = append(bad, "customer.email")
	}
	if !phonePattern.MatchString(in.Customer.Phone) {
		bad = append(bad, "customer.phone")
	}
	if !validText(in.ShippingAddress, 10, 500) {
		bad = append(bad, "shipping_address")
	}
	return bad
}

// validText: panjang dalam karakter (bukan byte) setelah trim, tanpa karakter kontrol (Cc) maupun karakter
// format tak terlihat (Cf: zero-width, bidi override, BOM) yang bisa menipu tampilan di dashboard CS atau label.
func validText(s string, minLen, maxLen int) bool {
	n := utf8.RuneCountInString(strings.TrimSpace(s))
	return n >= minLen && n <= maxLen && strings.IndexFunc(s, invisible) < 0
}

func invisible(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }

// validEmail menerima alamat tunggal tanpa nama tampilan (mis. "a@b.c", bukan "A <a@b.c>").
func validEmail(s string) bool {
	if len(s) < 3 || len(s) > 254 {
		return false
	}
	addr, err := mail.ParseAddress(s)
	return err == nil && addr.Address == s && addr.Name == "" && strings.Contains(s[strings.LastIndexByte(s, '@')+1:], ".")
}

// RequestHash adalah hash kanonik body checkout untuk membandingkan permintaan ulang dengan key yang sama.
// Struct Go di-marshal dengan urutan field tetap, jadi hasilnya deterministik.
func RequestHash(in CheckoutInput) []byte {
	b, _ := json.Marshal(in) // tipe tetap tanpa map/channel, tidak bisa gagal
	h := sha256.Sum256(b)
	return h[:]
}
