// Package cart menyediakan keranjang tamu yang diakses dengan token rahasia (spec 002, REQ-002-1..3).
package cart

import (
	"context"
	"errors"
)

// Batas keranjang (spec 002, dikonfirmasi G1).
const (
	MaxQuantity = 10
	MaxItems    = 20
)

// Status keranjang.
const (
	StatusOpen       = "OPEN"
	StatusCheckedOut = "CHECKED_OUT"
)

// Item adalah satu produk di keranjang dengan harga saat ini.
type Item struct {
	ProductID string
	SKU       string
	Name      string
	Quantity  int
	UnitPrice int64
}

// Subtotal = harga satuan × kuantitas.
func (i Item) Subtotal() int64 { return i.UnitPrice * int64(i.Quantity) }

// Cart adalah keranjang beserta isinya.
type Cart struct {
	ID     string
	Status string
	Items  []Item
}

// Total adalah jumlah subtotal semua item.
func (c Cart) Total() int64 {
	var t int64
	for _, it := range c.Items {
		t += it.Subtotal()
	}
	return t
}

// Error domain keranjang.
var (
	ErrNotFound        = errors.New("keranjang tidak ditemukan")
	ErrCheckedOut      = errors.New("keranjang sudah checkout")
	ErrLimitExceeded   = errors.New("keranjang melebihi 20 produk")
	ErrProductNotFound = errors.New("produk tidak ditemukan")
)

// Store adalah akses data keranjang yang dibutuhkan handler.
type Store interface {
	// Create menyimpan keranjang baru dengan hash token dan mengembalikan ID-nya.
	Create(ctx context.Context, tokenHash []byte) (string, error)
	// Authorize mengembalikan ErrNotFound bila keranjang tidak ada atau token tidak cocok.
	Authorize(ctx context.Context, id, token string) error
	Get(ctx context.Context, id string) (Cart, error)
	// SetItem mengatur kuantitas produk (0 = hapus).
	SetItem(ctx context.Context, id, productID string, quantity int) error
}
