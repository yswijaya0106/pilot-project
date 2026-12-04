package payment

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/jackc/pgx/v5"

	"github.com/yswijaya0106/pilot-project/internal/stock"
)

const (
	// ExpiryBatchSize: order per transaksi job (plan 003, efisiensi).
	ExpiryBatchSize = 100
	// keyCleanupBatch: baris idempotency_keys yang dihapus per transaksi.
	keyCleanupBatch = 1000
)

// Alasan order kedaluwarsa dilewati pada satu putaran (label metrik expiry_job_skipped_total).
const (
	SkipStockBusy         = "stock_busy"         // baris stok sedang dikunci (checkout/webhook) atau tidak ada; dicoba putaran berikutnya
	SkipStockInconsistent = "stock_inconsistent" // reserved < kuantitas order: stok tidak bisa dilepas, perlu ops
)

// Skip adalah order kedaluwarsa yang dilewati pada satu putaran.
type Skip struct {
	OrderID string
	Reason  string
}

// ExpiryStats adalah hasil satu putaran job.
type ExpiryStats struct {
	Expired     int
	KeysDeleted int
	Skipped     []Skip
}

// ExpireOnce menjalankan satu putaran job (REQ-003-6, -8): kedaluwarsakan order lewat expires_at dalam batch, lalu
// hapus respons idempotency > 24 jam. Order yang stoknya sibuk atau tidak konsisten dilewati (dicatat di Skipped)
// tanpa menghentikan order lain; pembersihan selalu dijalankan, juga bila fase kedaluwarsa gagal (review security
// T4). Pembersihan berjalan di transaksi terpisah dari batch yang memegang kunci order (review security T2).
func (s *Service) ExpireOnce(ctx context.Context) (ExpiryStats, error) {
	var (
		st      ExpiryStats
		exclude []string
		errs    []error
	)
	for {
		res, err := s.expireBatch(ctx, exclude)
		st.Expired += res.expired
		st.Skipped = append(st.Skipped, res.skipped...)
		for _, sk := range res.skipped {
			exclude = append(exclude, sk.OrderID)
		}
		if err != nil {
			errs = append(errs, err)
			break
		}
		if res.selected < ExpiryBatchSize {
			break
		}
	}
	deleted, err := s.cleanupKeys(ctx)
	st.KeysDeleted = deleted
	if err != nil {
		errs = append(errs, err)
	}
	return st, errors.Join(errs...)
}

func (s *Service) cleanupKeys(ctx context.Context) (int, error) {
	total := 0
	for {
		tag, err := s.pool.Exec(ctx, `DELETE FROM idempotency_keys WHERE ctid IN (
			SELECT ctid FROM idempotency_keys WHERE created_at < now() - interval '24 hours' LIMIT $1)`, keyCleanupBatch)
		if err != nil {
			return total, fmt.Errorf("hapus idempotency kedaluwarsa: %w", err)
		}
		total += int(tag.RowsAffected())
		if tag.RowsAffected() < keyCleanupBatch {
			return total, nil
		}
	}
}

type batchResult struct {
	selected, expired int
	skipped           []Skip
}

type orderItem struct {
	orderID, productID string
	qty                int
}

// expireBatch: satu transaksi, ≤ 100 order (ADR 0003). Urutan kunci order (FOR UPDATE SKIP LOCKED) → pembayaran →
// stok (berurutan, SKIP LOCKED), sama dengan webhook dan mulai bayar, tetapi job tidak pernah menunggu: order yang
// dipegang webhook/instance lain, dan order yang stoknya sibuk, dilewati. exclude: order yang sudah dilewati pada
// putaran ini.
func (s *Service) expireBatch(ctx context.Context, exclude []string) (batchResult, error) {
	var res batchResult
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		res = batchResult{}
		// Pengaman: semua kunci diambil tanpa menunggu; bila ada kunci di luar protokol, gagal cepat (55P03).
		if _, err := tx.Exec(ctx, "SET LOCAL lock_timeout = '500ms'"); err != nil {
			return fmt.Errorf("lock_timeout: %w", err)
		}
		rows, err := tx.Query(ctx, `SELECT id::text FROM orders WHERE status = 'PENDING_PAYMENT' AND expires_at < now()
			AND id <> ALL(coalesce($2::uuid[], '{}')) ORDER BY expires_at LIMIT $1 FOR UPDATE SKIP LOCKED`, ExpiryBatchSize, exclude)
		if err != nil {
			return fmt.Errorf("pilih order kedaluwarsa: %w", err)
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return fmt.Errorf("pilih order kedaluwarsa: %w", err)
		}
		res.selected = len(ids)
		if len(ids) == 0 {
			return nil
		}
		items, err := loadItems(ctx, tx, ids)
		if err != nil {
			return err
		}
		keep, lines, skipped, err := lockReleasable(ctx, tx, ids, items)
		if err != nil {
			return err
		}
		res.skipped = skipped
		if len(keep) == 0 {
			return nil
		}
		if err := expireOrders(ctx, tx, keep, lines); err != nil {
			return err
		}
		res.expired = len(keep)
		return nil
	})
	if err != nil {
		return batchResult{skipped: res.skipped[:0]}, mapDBError(err)
	}
	return res, nil
}

func loadItems(ctx context.Context, tx pgx.Tx, ids []string) ([]orderItem, error) {
	rows, err := tx.Query(ctx, `SELECT order_id::text, product_id::text, quantity FROM order_items WHERE order_id = ANY($1::uuid[])`, ids)
	if err != nil {
		return nil, fmt.Errorf("baca item order: %w", err)
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (orderItem, error) {
		var it orderItem
		err := row.Scan(&it.orderID, &it.productID, &it.qty)
		return it, err
	})
	if err != nil {
		return nil, fmt.Errorf("baca item order: %w", err)
	}
	return items, nil
}

// lockReleasable mengunci stok tanpa menunggu dan memilah order: produk yang barisnya tidak terkunci (sibuk/hilang)
// atau reserved-nya kurang dari total kuantitas order terpilih membuat semua order berisi produk itu dilewati.
// Mengeluarkan order hanya menurunkan total produk lain, jadi satu lintasan cukup.
func lockReleasable(ctx context.Context, tx pgx.Tx, ids []string, items []orderItem) (keep []string, lines []stock.Line, skipped []Skip, err error) {
	total := sumByProduct(items, nil)
	pids := sortedKeys(total)
	levels, err := stock.TryLockOrdered(ctx, tx, pids)
	if err != nil {
		return nil, nil, nil, err
	}
	reason := skipReasons(items, badProducts(total, levels))
	for _, id := range ids {
		if r, skip := reason[id]; skip {
			skipped = append(skipped, Skip{OrderID: id, Reason: r})
		} else {
			keep = append(keep, id)
		}
	}
	release := sumByProduct(items, reason)
	for _, pid := range pids {
		if q := release[pid]; q > 0 {
			lines = append(lines, stock.Line{ProductID: pid, Quantity: q})
		}
	}
	return keep, lines, skipped, nil
}

// sumByProduct menjumlahkan kuantitas per produk, kecuali item order yang ada di skip.
func sumByProduct(items []orderItem, skip map[string]string) map[string]int {
	total := map[string]int{}
	for _, it := range items {
		if _, s := skip[it.orderID]; !s {
			total[it.productID] += it.qty
		}
	}
	return total
}

func sortedKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// badProducts: produk tanpa kunci (sibuk/tidak ada) atau reserved < total kuantitas yang akan dilepas.
func badProducts(total map[string]int, levels map[string]stock.Level) map[string]string {
	bad := map[string]string{}
	for pid, qty := range total {
		if l, ok := levels[pid]; !ok {
			bad[pid] = SkipStockBusy
		} else if l.Reserved < qty {
			bad[pid] = SkipStockInconsistent
		}
	}
	return bad
}

// skipReasons: alasan per order yang berisi produk bermasalah; stock_inconsistent didahulukan (perlu ops).
func skipReasons(items []orderItem, bad map[string]string) map[string]string {
	reason := map[string]string{}
	for _, it := range items {
		if r, ok := bad[it.productID]; ok && reason[it.orderID] != SkipStockInconsistent {
			reason[it.orderID] = r
		}
	}
	return reason
}

// expireOrders: pembayaran PENDING → EXPIRED, lepas stok (sudah terkunci), order → EXPIRED, riwayat 'expired'.
func expireOrders(ctx context.Context, tx pgx.Tx, ids []string, lines []stock.Line) error {
	if _, err := tx.Exec(ctx, `UPDATE payments SET status = 'EXPIRED', updated_at = now()
		WHERE order_id = ANY($1::uuid[]) AND status = 'PENDING'`, ids); err != nil {
		return fmt.Errorf("kedaluwarsakan pembayaran: %w", err)
	}
	if len(lines) > 0 {
		if err := stock.Release(ctx, tx, lines); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, "UPDATE orders SET status = 'EXPIRED' WHERE id = ANY($1::uuid[])", ids); err != nil {
		return fmt.Errorf("order EXPIRED: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO order_status_history (order_id, from_status, to_status, reason)
		SELECT id, 'PENDING_PAYMENT', 'EXPIRED', 'expired' FROM unnest($1::uuid[]) AS id`, ids); err != nil {
		return fmt.Errorf("riwayat status: %w", err)
	}
	return nil
}
