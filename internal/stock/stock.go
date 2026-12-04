// Package stock adalah satu-satunya jalur penulisan tabel stock (ADR 0002, catatan implementasi): baris stok
// selalu dikunci berurutan menurut product_id sebelum diubah, sehingga checkout, pembayaran, dan job
// kedaluwarsa tidak saling deadlock.
package stock

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// Line adalah kuantitas satu produk.
type Line struct {
	ProductID string
	Quantity  int
}

// Level adalah isi stok satu produk saat dikunci.
type Level struct {
	OnHand   int
	Reserved int
}

// Available = on_hand − reserved, minimal 0.
func (l Level) Available() int { return 0 }

// LockOrdered mengunci baris stok produk yang diminta, berurutan menurut product_id, dan mengembalikan levelnya.
// Produk tanpa baris stok tidak ada di map. Wajib dipanggil sebelum Reserve, Release, atau Sell di transaksi yang sama.
func LockOrdered(ctx context.Context, tx pgx.Tx, productIDs []string) (map[string]Level, error) {
	return nil, nil
}

// Reserve menambah reserved (checkout).
func Reserve(ctx context.Context, tx pgx.Tx, lines []Line) error { return nil }

// Release mengurangi reserved (order kedaluwarsa).
func Release(ctx context.Context, tx pgx.Tx, lines []Line) error { return nil }

// Sell mengurangi on_hand dan reserved (pembayaran berhasil).
func Sell(ctx context.Context, tx pgx.Tx, lines []Line) error { return nil }
