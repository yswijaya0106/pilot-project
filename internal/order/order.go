// Package order menyediakan checkout atomik dan order (spec 002, REQ-002-4..8, ADR 0002).
package order

import (
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/yswijaya0106/pilot-project/internal/idempotency"
)

// PaymentWindow adalah batas waktu pembayaran (spec 002, dikonfirmasi G1).
const PaymentWindow = 15 * time.Minute

// StatusPendingPayment adalah status awal order.
const StatusPendingPayment = "PENDING_PAYMENT"

// Customer adalah data pribadi pelanggan (klasifikasi data plan 002): tidak pernah di log.
type Customer struct {
	Name  string `json:"name"`
	Email string `json:"email"`
	Phone string `json:"phone"`
}

const redacted = "[data pribadi]"

// String memastikan Customer tidak tercetak lewat fmt (standar 1.3 L7).
func (Customer) String() string { return redacted }

// LogValue memastikan Customer tidak tercetak lewat slog (standar 1.3 L7).
func (Customer) LogValue() slog.Value { return slog.StringValue(redacted) }

// CheckoutInput adalah body checkout.
type CheckoutInput struct {
	Customer        Customer `json:"customer"`
	ShippingAddress string   `json:"shipping_address"`
}

// String memastikan CheckoutInput (nama, email, telepon, alamat) tidak tercetak lewat fmt (standar 1.3 L7).
func (CheckoutInput) String() string { return redacted }

// LogValue memastikan CheckoutInput tidak tercetak lewat slog (standar 1.3 L7).
func (CheckoutInput) LogValue() slog.Value { return slog.StringValue(redacted) }

// Item adalah item order dengan harga snapshot.
type Item struct {
	ProductID string
	SKU       string
	Name      string
	Quantity  int
	UnitPrice int64
}

// Order adalah ringkasan order tanpa data pribadi.
type Order struct {
	ID        string
	CartID    string
	Status    string
	Items     []Item
	Total     int64
	ExpiresAt time.Time
	CreatedAt time.Time
}

// Shortage menjelaskan item yang stoknya kurang.
type Shortage struct {
	ProductID string `json:"product_id"`
	Requested int    `json:"requested"`
	Available int    `json:"available"`
}

// OutOfStockError dikembalikan bila ada item yang stoknya kurang; tidak ada stok yang dipesan.
type OutOfStockError struct{ Shortages []Shortage }

func (e *OutOfStockError) Error() string {
	return fmt.Sprintf("stok kurang untuk %d produk", len(e.Shortages))
}

// Error domain checkout.
var (
	ErrCartNotFound  = errors.New("keranjang tidak ditemukan")
	ErrCheckedOut    = errors.New("keranjang sudah checkout")
	ErrEmptyCart     = errors.New("keranjang kosong")
	ErrOrderNotFound = errors.New("order tidak ditemukan")
	ErrLockTimeout   = errors.New("menunggu kunci stok melebihi batas waktu")
)

// Error idempotency (paket bersama internal/idempotency), diekspor ulang agar pemakai paket order tidak berubah.
var (
	ErrKeyReused  = idempotency.ErrKeyReused
	ErrInProgress = idempotency.ErrInProgress
)
