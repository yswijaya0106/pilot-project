package order

import (
	"bytes"
	"slices"
	"strings"
	"testing"
)

func validInput() CheckoutInput {
	return CheckoutInput{
		Customer:        Customer{Name: "Budi Uji", Email: "budi.uji@example.test", Phone: "+6281200000001"},
		ShippingAddress: "Jl. Contoh No. 1, Jakarta",
	}
}

// TC-002-20 (AC-002-9): format idempotency key.
func TestTC002_20_ValidKey(t *testing.T) {
	for _, k := range []string{strings.Repeat("a", 8), strings.Repeat("Z", 64), "order_2026-12-04"} {
		if !ValidKey(k) {
			t.Errorf("ValidKey(%q) = false", k)
		}
	}
	for _, k := range []string{"", strings.Repeat("a", 7), strings.Repeat("a", 65), "kunci!kunci", "kunci kunci", "ключ-ключ-ключ"} {
		if ValidKey(k) {
			t.Errorf("ValidKey(%q) = true", k)
		}
	}
}

// TC-002-22 (AC-002-11): data pelanggan tidak valid → nama field yang salah.
func TestTC002_22_InvalidCustomerData(t *testing.T) {
	cases := map[string]struct {
		mutate func(*CheckoutInput)
		field  string
	}{
		"email tanpa @":          {func(in *CheckoutInput) { in.Customer.Email = "budi.example.test" }, "customer.email"},
		"email dengan nama":      {func(in *CheckoutInput) { in.Customer.Email = "Budi <budi@example.test>" }, "customer.email"},
		"telepon luar negeri":    {func(in *CheckoutInput) { in.Customer.Phone = "+15550000000" }, "customer.phone"},
		"telepon terlalu pendek": {func(in *CheckoutInput) { in.Customer.Phone = "0812345" }, "customer.phone"},
		"telepon 14 digit":       {func(in *CheckoutInput) { in.Customer.Phone = "08123456789012" }, "customer.phone"},
		"nama kosong":            {func(in *CheckoutInput) { in.Customer.Name = "   " }, "customer.name"},
		"nama 101 karakter":      {func(in *CheckoutInput) { in.Customer.Name = strings.Repeat("a", 101) }, "customer.name"},
		"nama karakter kontrol":  {func(in *CheckoutInput) { in.Customer.Name = "Budi\nUji" }, "customer.name"},
		"nama hanya zero-width":  {func(in *CheckoutInput) { in.Customer.Name = "\u200b" }, "customer.name"},
		"alamat bidi override":   {func(in *CheckoutInput) { in.ShippingAddress = "Jl. Contoh \u202eNo. 1, Jakarta" }, "shipping_address"},
		"nama BOM":               {func(in *CheckoutInput) { in.Customer.Name = "\ufeffBudi" }, "customer.name"},
		"alamat 9 karakter":      {func(in *CheckoutInput) { in.ShippingAddress = "Jl. Pndk" }, "shipping_address"},
		"alamat 501 karakter":    {func(in *CheckoutInput) { in.ShippingAddress = strings.Repeat("a", 501) }, "shipping_address"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			in := validInput()
			c.mutate(&in)
			if got := Validate(in); !slices.Equal(got, []string{c.field}) {
				t.Fatalf("Validate = %v, want [%s]", got, c.field)
			}
		})
	}
	all := Validate(CheckoutInput{})
	if len(all) != 4 {
		t.Fatalf("input kosong: %v, want 4 field", all)
	}
}

// TC-002-23 (AC-002-11): nilai di batas diterima.
func TestTC002_23_CustomerBoundaries(t *testing.T) {
	cases := map[string]func(*CheckoutInput){
		"telepon 0 + 8 digit":    func(in *CheckoutInput) { in.Customer.Phone = "081234567" },
		"telepon +62 + 12 digit": func(in *CheckoutInput) { in.Customer.Phone = "+62812345678901" },
		"nama 100 karakter":      func(in *CheckoutInput) { in.Customer.Name = strings.Repeat("é", 100) },
		"alamat 10 karakter":     func(in *CheckoutInput) { in.ShippingAddress = strings.Repeat("a", 10) },
		"alamat 500 karakter":    func(in *CheckoutInput) { in.ShippingAddress = strings.Repeat("a", 500) },
	}
	for name, mutate := range cases {
		in := validInput()
		mutate(&in)
		if got := Validate(in); len(got) != 0 {
			t.Errorf("%s: Validate = %v, want valid", name, got)
		}
	}
	in := validInput()
	in.Customer.Phone = "+628123456789012" // +62 + 13 digit
	if got := Validate(in); !slices.Equal(got, []string{"customer.phone"}) {
		t.Errorf("+62 + 13 digit: %v, want [customer.phone]", got)
	}
}

func TestRequestHash(t *testing.T) {
	a, b := validInput(), validInput()
	if len(RequestHash(a)) != 32 || !bytes.Equal(RequestHash(a), RequestHash(b)) {
		t.Fatal("hash tidak 32 byte atau tidak deterministik")
	}
	b.ShippingAddress += " (rumah)"
	if bytes.Equal(RequestHash(a), RequestHash(b)) {
		t.Fatal("hash sama untuk isi berbeda")
	}
}

func TestCustomerNeverPrintsPersonalData(t *testing.T) {
	c := validInput().Customer
	in := validInput()
	for _, s := range []string{c.String(), c.LogValue().String(), in.String(), in.LogValue().String()} {
		if strings.Contains(s, "Budi") || strings.Contains(s, "example.test") || strings.Contains(s, "0812") || strings.Contains(s, "Contoh") {
			t.Fatalf("Customer tercetak: %q", s)
		}
	}
}
