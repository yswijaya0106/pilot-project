// Package catalog menyediakan katalog produk dan stok tersedia (spec 001).
package catalog

import (
	"context"
	"errors"
	"time"
)

// Product adalah produk aktif beserta stok tersedia.
type Product struct {
	ID          string
	SKU         string
	Name        string
	Description string
	PriceAmount int64
	Currency    string
	Available   int
	CreatedAt   time.Time
}

// ErrNotFound berarti produk tidak ada atau nonaktif; keduanya sengaja tidak dibedakan (TC-001-9).
var ErrNotFound = errors.New("produk tidak ditemukan")

// AvailableStock = on_hand − reserved, tidak pernah negatif (REQ-001-3).
func AvailableStock(onHand, reserved int) int { return -1 }

// Cursor adalah posisi keyset halaman berikutnya: produk terakhir yang sudah dikirim.
type Cursor struct {
	CreatedAt time.Time
	ID        string
}

// EncodeCursor membuat cursor buram (opaque) untuk klien.
func EncodeCursor(c Cursor) string { return "" }

// DecodeCursor mem-parsing cursor dari klien; error untuk cursor apa pun yang tidak valid.
func DecodeCursor(s string) (Cursor, error) { return Cursor{}, nil }

// ValidID melaporkan apakah s adalah UUID kanonik (8-4-4-4-12 hex).
func ValidID(s string) bool { return true }

// Store adalah akses data yang dibutuhkan handler.
type Store interface {
	ListActive(ctx context.Context, after *Cursor, limit int) ([]Product, error)
	GetActive(ctx context.Context, id string) (Product, error)
}
