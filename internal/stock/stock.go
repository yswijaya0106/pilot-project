// Package stock adalah satu-satunya jalur penulisan tabel stock (ADR 0002, catatan implementasi): baris stok
// selalu dikunci berurutan menurut product_id sebelum diubah, sehingga checkout, pembayaran, dan job
// kedaluwarsa tidak saling deadlock.
package stock

import (
	"context"
	"fmt"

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
func (l Level) Available() int { return max(l.OnHand-l.Reserved, 0) }

// LockOrdered mengunci baris stok produk yang diminta, berurutan menurut product_id (uuid), dan mengembalikan
// levelnya. Produk tanpa baris stok tidak ada di map. Wajib dipanggil sebelum Reserve, Release, atau Sell di
// transaksi yang sama.
func LockOrdered(ctx context.Context, tx pgx.Tx, productIDs []string) (map[string]Level, error) {
	// Alias kolom keluaran (pid) sengaja berbeda dari kolom tabel agar ORDER BY memakai uuid s.product_id.
	rows, err := tx.Query(ctx, `SELECT s.product_id::text AS pid, s.on_hand, s.reserved FROM stock s
		WHERE s.product_id = ANY($1::uuid[]) ORDER BY s.product_id FOR UPDATE`, productIDs)
	if err != nil {
		return nil, fmt.Errorf("kunci stok: %w", err)
	}
	levels := make(map[string]Level, len(productIDs))
	var (
		pid string
		l   Level
	)
	if _, err := pgx.ForEachRow(rows, []any{&pid, &l.OnHand, &l.Reserved}, func() error { levels[pid] = l; return nil }); err != nil {
		return nil, fmt.Errorf("kunci stok: %w", err)
	}
	return levels, nil
}

// Reserve menambah reserved (checkout).
func Reserve(ctx context.Context, tx pgx.Tx, lines []Line) error {
	return apply(ctx, tx, "pesan stok", `UPDATE stock s SET reserved = s.reserved + v.qty, updated_at = now()
		FROM unnest($1::uuid[], $2::int[]) AS v(pid, qty) WHERE s.product_id = v.pid`, lines)
}

// Release mengurangi reserved (order kedaluwarsa).
func Release(ctx context.Context, tx pgx.Tx, lines []Line) error {
	return apply(ctx, tx, "lepas stok", `UPDATE stock s SET reserved = s.reserved - v.qty, updated_at = now()
		FROM unnest($1::uuid[], $2::int[]) AS v(pid, qty) WHERE s.product_id = v.pid`, lines)
}

// Sell mengurangi on_hand dan reserved (pembayaran berhasil).
func Sell(ctx context.Context, tx pgx.Tx, lines []Line) error {
	return apply(ctx, tx, "jual stok", `UPDATE stock s SET on_hand = s.on_hand - v.qty, reserved = s.reserved - v.qty, updated_at = now()
		FROM unnest($1::uuid[], $2::int[]) AS v(pid, qty) WHERE s.product_id = v.pid`, lines)
}

// apply menjalankan satu UPDATE untuk semua baris dan gagal bila tidak tepat satu baris per line; check constraint tabel stock (stok tidak negatif,
// reserved ≤ on_hand) menolak operasi yang melebihi jumlah terpesan.
func apply(ctx context.Context, tx pgx.Tx, op, sql string, lines []Line) error {
	pids := make([]string, len(lines))
	qtys := make([]int32, len(lines))
	for i, l := range lines {
		pids[i], qtys[i] = l.ProductID, int32(l.Quantity)
	}
	tag, err := tx.Exec(ctx, sql, pids, qtys)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	// UPDATE … FROM mengubah setiap baris paling banyak sekali: produk tanpa baris stok atau product_id ganda
	// membuat jumlah baris kurang dari jumlah line, dan sebagian kuantitas akan hilang diam-diam.
	if n := tag.RowsAffected(); n != int64(len(lines)) {
		return fmt.Errorf("%s: %d baris stok berubah untuk %d line (produk tanpa stok atau id ganda)", op, n, len(lines))
	}
	return nil
}

// TryLockOrdered seperti LockOrdered tetapi tidak pernah menunggu: baris yang sedang dikunci transaksi lain (atau
// tidak ada) tidak ada di map. Dipakai job kedaluwarsa agar tidak memegang kunci order sambil menunggu stok
// (review security T4).
func TryLockOrdered(ctx context.Context, tx pgx.Tx, productIDs []string) (map[string]Level, error) {
	rows, err := tx.Query(ctx, `SELECT s.product_id::text AS pid, s.on_hand, s.reserved FROM stock s
		WHERE s.product_id = ANY($1::uuid[]) ORDER BY s.product_id FOR UPDATE SKIP LOCKED`, productIDs)
	if err != nil {
		return nil, fmt.Errorf("kunci stok (skip locked): %w", err)
	}
	levels := make(map[string]Level, len(productIDs))
	var (
		pid string
		l   Level
	)
	if _, err := pgx.ForEachRow(rows, []any{&pid, &l.OnHand, &l.Reserved}, func() error { levels[pid] = l; return nil }); err != nil {
		return nil, fmt.Errorf("kunci stok (skip locked): %w", err)
	}
	return levels, nil
}
