package payment

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/yswijaya0106/pilot-project/internal/stock"
)

const (
	// ExpiryBatchSize: order per transaksi job (plan 003, efisiensi).
	ExpiryBatchSize = 100
	// keyCleanupBatch: baris idempotency_keys yang dihapus per transaksi.
	keyCleanupBatch = 1000
)

// ExpiryStats adalah hasil satu putaran job.
type ExpiryStats struct {
	Expired     int
	KeysDeleted int
}

// ExpireOnce menjalankan satu putaran job (REQ-003-6, -8): kedaluwarsakan semua order lewat expires_at dalam batch,
// lalu hapus respons idempotency > 24 jam. Pembersihan berjalan di transaksi terpisah dari batch yang memegang
// kunci order (catatan review security T2). Aman dijalankan beberapa instance sekaligus (SKIP LOCKED).
func (s *Service) ExpireOnce(ctx context.Context) (ExpiryStats, error) {
	var st ExpiryStats
	for {
		n, err := s.expireBatch(ctx)
		st.Expired += n
		if err != nil {
			return st, err
		}
		if n < ExpiryBatchSize {
			break
		}
	}
	for {
		tag, err := s.pool.Exec(ctx, `DELETE FROM idempotency_keys WHERE ctid IN (
			SELECT ctid FROM idempotency_keys WHERE created_at < now() - interval '24 hours' LIMIT $1)`, keyCleanupBatch)
		if err != nil {
			return st, fmt.Errorf("hapus idempotency kedaluwarsa: %w", err)
		}
		st.KeysDeleted += int(tag.RowsAffected())
		if tag.RowsAffected() < keyCleanupBatch {
			return st, nil
		}
	}
}

// expireBatch: satu transaksi, ≤ 100 order (ADR 0003). Urutan kunci order (FOR UPDATE SKIP LOCKED) → pembayaran →
// stok (berurutan), sama dengan webhook dan mulai bayar. Order yang sedang dipegang webhook/instance lain dilewati.
func (s *Service) expireBatch(ctx context.Context) (int, error) {
	var n int
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// Order sudah dikunci SKIP LOCKED; kunci stok bisa sedang dipegang checkout → gagal cepat, coba putaran lagi.
		if _, err := tx.Exec(ctx, "SET LOCAL lock_timeout = '500ms'"); err != nil {
			return fmt.Errorf("lock_timeout: %w", err)
		}
		rows, err := tx.Query(ctx, `SELECT id::text FROM orders WHERE status = 'PENDING_PAYMENT' AND expires_at < now()
			ORDER BY expires_at LIMIT $1 FOR UPDATE SKIP LOCKED`, ExpiryBatchSize)
		if err != nil {
			return fmt.Errorf("pilih order kedaluwarsa: %w", err)
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return fmt.Errorf("pilih order kedaluwarsa: %w", err)
		}
		if len(ids) == 0 {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE payments SET status = 'EXPIRED', updated_at = now()
			WHERE order_id = ANY($1::uuid[]) AND status = 'PENDING'`, ids); err != nil {
			return fmt.Errorf("kedaluwarsakan pembayaran: %w", err)
		}
		if err := releaseStock(ctx, tx, ids); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE orders SET status = 'EXPIRED' WHERE id = ANY($1::uuid[])", ids); err != nil {
			return fmt.Errorf("order EXPIRED: %w", err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO order_status_history (order_id, from_status, to_status, reason)
			SELECT id, 'PENDING_PAYMENT', 'EXPIRED', 'expired' FROM unnest($1::uuid[]) AS id`, ids); err != nil {
			return fmt.Errorf("riwayat status: %w", err)
		}
		n = len(ids)
		return nil
	})
	if err != nil {
		return 0, mapDBError(err)
	}
	return n, nil
}

// releaseStock melepas reserved untuk semua item order (dijumlahkan per produk agar satu baris per produk).
func releaseStock(ctx context.Context, tx pgx.Tx, orderIDs []string) error {
	rows, err := tx.Query(ctx, `SELECT product_id::text, sum(quantity)::int FROM order_items
		WHERE order_id = ANY($1::uuid[]) GROUP BY product_id ORDER BY product_id`, orderIDs)
	if err != nil {
		return fmt.Errorf("jumlahkan item: %w", err)
	}
	lines, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (stock.Line, error) {
		var l stock.Line
		err := row.Scan(&l.ProductID, &l.Quantity)
		return l, err
	})
	if err != nil {
		return fmt.Errorf("jumlahkan item: %w", err)
	}
	pids := make([]string, len(lines))
	for i, l := range lines {
		pids[i] = l.ProductID
	}
	if _, err := stock.LockOrdered(ctx, tx, pids); err != nil {
		return err
	}
	return stock.Release(ctx, tx, lines)
}
