// Package catalog menyediakan katalog produk dan stok tersedia (spec 001).
package catalog

import (
	"context"
	"encoding/base64"
	"encoding/json"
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
func AvailableStock(onHand, reserved int) int {
	return max(onHand-reserved, 0)
}

// Cursor adalah posisi keyset halaman berikutnya: produk terakhir yang sudah dikirim.
type Cursor struct {
	CreatedAt time.Time
	ID        string
}

const maxCursorLen = 200

type cursorWire struct {
	T string `json:"t"`
	I string `json:"i"`
}

var errBadCursor = errors.New("cursor tidak valid")

// EncodeCursor membuat cursor buram (opaque) untuk klien.
func EncodeCursor(c Cursor) string {
	b, _ := json.Marshal(cursorWire{T: c.CreatedAt.UTC().Format(time.RFC3339Nano), I: c.ID}) // tipe tetap, tidak bisa gagal
	return base64.RawURLEncoding.EncodeToString(b)
}

// DecodeCursor mem-parsing cursor dari klien; error untuk cursor apa pun yang tidak valid.
func DecodeCursor(s string) (Cursor, error) {
	if s == "" || len(s) > maxCursorLen {
		return Cursor{}, errBadCursor
	}
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return Cursor{}, errBadCursor
	}
	var w cursorWire
	if err := json.Unmarshal(raw, &w); err != nil || !ValidID(w.I) {
		return Cursor{}, errBadCursor
	}
	t, err := time.Parse(time.RFC3339Nano, w.T)
	if err != nil {
		return Cursor{}, errBadCursor
	}
	return Cursor{CreatedAt: t, ID: w.I}, nil
}

// ValidID melaporkan apakah s adalah UUID kanonik (8-4-4-4-12 hex).
func ValidID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i := range len(s) {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if s[i] != '-' {
				return false
			}
		} else if !isHexDigit(s[i]) {
			return false
		}
	}
	return true
}

func isHexDigit(c byte) bool {
	return ('0' <= c && c <= '9') || ('a' <= c && c <= 'f') || ('A' <= c && c <= 'F')
}

// Store adalah akses data yang dibutuhkan handler. ListActive mengembalikan maksimal limit+1 produk:
// item ke-(limit+1) hanya menandakan ada halaman berikutnya, tanpa query COUNT (plan 001).
type Store interface {
	ListActive(ctx context.Context, after *Cursor, limit int) ([]Product, error)
	GetActive(ctx context.Context, id string) (Product, error)
}
