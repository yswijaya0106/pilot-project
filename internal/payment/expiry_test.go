package payment_test

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"testing"
	"time"
)

// seeded adalah order sintetis untuk uji job (dibuat langsung lewat SQL agar ratusan order cepat).
type seeded struct{ OrderID, Ref string }

// seedOrders membuat n order PENDING_PAYMENT (qty × produk pid) dengan pembayaran PENDING dan expires_at = exp,
// lalu menambah stock.reserved sesuai (seperti checkout).
func (e env) seedOrders(t *testing.T, pid string, n, qty int, exp time.Time) []seeded {
	t.Helper()
	ctx := context.Background()
	rows, err := e.pool.Query(ctx, `
		WITH c AS (
			INSERT INTO carts (token_hash, status) SELECT sha256(gen_random_uuid()::text::bytea), 'CHECKED_OUT' FROM generate_series(1, $1) RETURNING id),
		o AS (
			INSERT INTO orders (cart_id, total_amount, customer_name, customer_email, customer_phone, shipping_address, expires_at)
			SELECT id, 1000 * $2, 'Budi Uji', 'budi.uji@example.test', '+6281200000001', 'Jl. Contoh No. 1, Jakarta', $3 FROM c RETURNING id),
		i AS (
			INSERT INTO order_items (order_id, product_id, sku, name, unit_price, quantity) SELECT id, $4::uuid, 'SKU-SEED', 'Produk', 1000, $2 FROM o),
		p AS (
			INSERT INTO payments (order_id, provider_ref, amount, status)
			SELECT id, 'fp_' || substr(replace(gen_random_uuid()::text, '-', ''), 1, 22), 1000 * $2, 'PENDING' FROM o RETURNING order_id, provider_ref)
		SELECT order_id::text, provider_ref FROM p`, n, qty, exp, pid)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []seeded
	for rows.Next() {
		var s seeded
		if err := rows.Scan(&s.OrderID, &s.Ref); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	if rows.Err() != nil || len(out) != n {
		t.Fatalf("seed: %v, %d order", rows.Err(), len(out))
	}
	if _, err := e.pool.Exec(ctx, "UPDATE stock SET reserved = reserved + $2 WHERE product_id = $1", pid, n*qty); err != nil {
		t.Fatal(err)
	}
	return out
}

func (e env) product(t *testing.T, sku string, onHand int) string {
	t.Helper()
	var id string
	ctx := context.Background()
	if err := e.pool.QueryRow(ctx, "INSERT INTO products (sku, name, price_amount) VALUES ($1, $1, 1000) RETURNING id", sku).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, "INSERT INTO stock (product_id, on_hand) VALUES ($1, $2)", id, onHand); err != nil {
		t.Fatal(err)
	}
	return id
}

func (e env) stockLevel(t *testing.T, pid string) (onHand, reserved int) {
	t.Helper()
	if err := e.pool.QueryRow(context.Background(), "SELECT on_hand, reserved FROM stock WHERE product_id = $1", pid).Scan(&onHand, &reserved); err != nil {
		t.Fatal(err)
	}
	return onHand, reserved
}

// TC-003-16 (AC-003-10): 3 order, 2 lewat expires_at → tepat 2 EXPIRED, pembayaran EXPIRED, reserved dilepas,
// riwayat 'expired'; order ketiga tidak berubah.
func TestTC003_16_ExpiryJob(t *testing.T) {
	e := newEnv(t)
	pid := e.product(t, "EXP", 100)
	past := e.seedOrders(t, pid, 2, 3, time.Now().Add(-time.Minute))
	future := e.seedOrders(t, pid, 1, 3, time.Now().Add(10*time.Minute))
	_, before := e.stockLevel(t, pid)
	stats, err := e.svc.ExpireOnce(context.Background())
	if err != nil || stats.Expired != 2 {
		t.Fatalf("ExpireOnce = %+v, %v", stats, err)
	}
	for _, o := range past {
		if n := e.count(t, `SELECT count(*) FROM orders o JOIN payments p ON p.order_id = o.id
			WHERE o.id = $1 AND o.status = 'EXPIRED' AND p.status = 'EXPIRED'`, o.OrderID); n != 1 {
			t.Errorf("order %s tidak EXPIRED", o.OrderID)
		}
		if n := e.count(t, `SELECT count(*) FROM order_status_history WHERE order_id = $1
			AND from_status = 'PENDING_PAYMENT' AND to_status = 'EXPIRED' AND reason = 'expired'`, o.OrderID); n != 1 {
			t.Errorf("riwayat expired order %s = %d", o.OrderID, n)
		}
	}
	if n := e.count(t, `SELECT count(*) FROM orders o JOIN payments p ON p.order_id = o.id
		WHERE o.id = $1 AND o.status = 'PENDING_PAYMENT' AND p.status = 'PENDING'`, future[0].OrderID); n != 1 {
		t.Error("order yang belum lewat ikut berubah")
	}
	if _, after := e.stockLevel(t, pid); after != before-6 {
		t.Fatalf("reserved %d → %d, ingin −6", before, after)
	}
	if stats, err := e.svc.ExpireOnce(context.Background()); err != nil || stats.Expired != 0 {
		t.Fatalf("putaran kedua = %+v, %v (harus idempoten)", stats, err)
	}
}

// TC-003-17 (AC-003-11): dua putaran job bersamaan atas 200 order kedaluwarsa → semua EXPIRED tepat sekali,
// reserved dilepas tepat sekali, tanpa error.
func TestTC003_17_ConcurrentJobs(t *testing.T) {
	e := newEnv(t)
	pid := e.product(t, "EXP", 1000)
	e.seedOrders(t, pid, 200, 2, time.Now().Add(-time.Minute))
	_, before := e.stockLevel(t, pid)
	var wg sync.WaitGroup
	total := make([]int, 2)
	for i := range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, err := e.svc.ExpireOnce(context.Background())
			if err != nil {
				t.Errorf("job %d: %v", i, err)
			}
			total[i] = s.Expired
		}()
	}
	wg.Wait()
	if total[0]+total[1] != 200 {
		t.Fatalf("expired = %v, jumlah ingin 200", total)
	}
	if n := e.count(t, "SELECT count(*) FROM orders WHERE status = 'EXPIRED'"); n != 200 {
		t.Fatalf("order EXPIRED = %d", n)
	}
	if n := e.count(t, "SELECT count(*) FROM order_status_history WHERE reason = 'expired'"); n != 200 {
		t.Fatalf("riwayat expired = %d (harus tepat sekali per order)", n)
	}
	if _, after := e.stockLevel(t, pid); after != before-400 {
		t.Fatalf("reserved %d → %d, ingin −400", before, after)
	}
}

// TC-003-18 (AC-003-11): webhook PAID bersamaan dengan job untuk 50 order yang tepat kedaluwarsa, 10 putaran →
// setiap order tepat satu status akhir (PAID+PAID, atau EXPIRED+PAID_LATE), stok konsisten, tanpa deadlock/5xx.
func TestTC003_18_WebhookRacesJob(t *testing.T) {
	for round := range 10 {
		// Subtest per putaran: pool DB-nya ditutup di akhir putaran (10 pool sekaligus menghabiskan max_connections).
		t.Run(fmt.Sprintf("putaran-%d", round), func(t *testing.T) { raceRound(t, round) })
	}
}

func raceRound(t *testing.T, round int) {
	e := newEnv(t)
	pid := e.product(t, "RACE", 1000)
	orders := e.seedOrders(t, pid, 50, 1, time.Now().Add(-time.Millisecond))
	onHand0, reserved0 := e.stockLevel(t, pid)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		if _, err := e.svc.ExpireOnce(context.Background()); err != nil {
			t.Errorf("putaran %d job: %v", round, err)
		}
	}()
	for i, o := range orders {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := e.send(t, event{EventID: o.Ref + "-evt", ProviderRef: o.Ref, Status: "PAID", Amount: 1000, Currency: "IDR"})
			if rec.Code != http.StatusOK {
				t.Errorf("putaran %d webhook %d: %d %s", round, i, rec.Code, rec.Body.String())
			}
		}()
	}
	wg.Wait()
	// Sisa order yang dilewati job (SKIP LOCKED saat webhook memegang kuncinya) sudah PAID; putaran berikutnya 0.
	if _, err := e.svc.ExpireOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	paid := e.count(t, `SELECT count(*) FROM orders o JOIN payments p ON p.order_id = o.id WHERE o.status = 'PAID' AND p.status = 'PAID'`)
	late := e.count(t, `SELECT count(*) FROM orders o JOIN payments p ON p.order_id = o.id WHERE o.status = 'EXPIRED' AND p.status = 'PAID_LATE'`)
	if paid+late != 50 {
		t.Fatalf("putaran %d: PAID %d + PAID_LATE %d ≠ 50", round, paid, late)
	}
	onHand, reserved := e.stockLevel(t, pid)
	if onHand != onHand0-paid || reserved != reserved0-50 {
		t.Fatalf("putaran %d: stok (%d,%d) → (%d,%d), paid %d", round, onHand0, reserved0, onHand, reserved, paid)
	}
}

// TC-003-20 (AC-003-13): hanya respons idempotency berumur > 24 jam yang dihapus.
func TestTC003_20_IdempotencyCleanup(t *testing.T) {
	e := newEnv(t)
	p := e.placeOrder(t, "P-1", 1000, 1) // key checkout
	ctx := context.Background()
	if rec := e.start(p, "pay-key-0001"); rec.Code != 201 {
		t.Fatal(rec.Body.String())
	}
	if _, err := e.pool.Exec(ctx, "UPDATE idempotency_keys SET created_at = now() - interval '25 hours' WHERE key = 'checkout-P-1'"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, "UPDATE idempotency_keys SET created_at = now() - interval '1 hour' WHERE key = 'pay-key-0001'"); err != nil {
		t.Fatal(err)
	}
	stats, err := e.svc.ExpireOnce(ctx)
	if err != nil || stats.KeysDeleted != 1 {
		t.Fatalf("ExpireOnce = %+v, %v", stats, err)
	}
	if n := e.count(t, "SELECT count(*) FROM idempotency_keys WHERE key = 'pay-key-0001'"); n != 1 {
		t.Fatal("key 1 jam ikut terhapus")
	}
	if n := e.count(t, "SELECT count(*) FROM idempotency_keys WHERE key = 'checkout-P-1'"); n != 0 {
		t.Fatal("key 25 jam tidak terhapus")
	}
}

// Batch: lebih dari satu batch (250 > 100) habis dalam satu putaran.
func TestExpiryProcessesAllBatches(t *testing.T) {
	e := newEnv(t)
	pid := e.product(t, "EXP", 1000)
	e.seedOrders(t, pid, 250, 1, time.Now().Add(-time.Minute))
	stats, err := e.svc.ExpireOnce(context.Background())
	if err != nil || stats.Expired != 250 {
		t.Fatalf("ExpireOnce = %+v, %v", stats, err)
	}
}

// ADR 0003: order yang sedang dipegang webhook/mulai bayar dilewati (SKIP LOCKED), bukan ditunggu; order lain tetap
// dikedaluwarsakan dan putaran tidak gagal karena lock_timeout.
func TestExpirySkipsLockedOrders(t *testing.T) {
	e := newEnv(t)
	pid := e.product(t, "EXP", 100)
	orders := e.seedOrders(t, pid, 2, 1, time.Now().Add(-time.Minute))
	ctx := context.Background()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SELECT 1 FROM orders WHERE id = $1 FOR NO KEY UPDATE", orders[0].OrderID); err != nil { // seperti webhook
		t.Fatal(err)
	}
	began := time.Now()
	stats, err := e.svc.ExpireOnce(ctx)
	if err != nil || stats.Expired != 1 {
		t.Fatalf("ExpireOnce = %+v, %v (order terkunci harus dilewati)", stats, err)
	}
	if d := time.Since(began); d > 400*time.Millisecond {
		t.Fatalf("job menunggu kunci %v", d)
	}
	if n := e.count(t, "SELECT count(*) FROM orders WHERE id = $1 AND status = 'EXPIRED'", orders[1].OrderID); n != 1 {
		t.Fatal("order yang tidak terkunci tidak dikedaluwarsakan")
	}
}

// Hanya pembayaran PENDING yang menjadi EXPIRED; pembayaran final (mis. FAILED) milik order yang kedaluwarsa tetap.
func TestExpiryKeepsFinalPayments(t *testing.T) {
	e := newEnv(t)
	pid := e.product(t, "EXP", 100)
	o := e.seedOrders(t, pid, 1, 1, time.Now().Add(-time.Minute))[0]
	if _, err := e.pool.Exec(context.Background(), "UPDATE payments SET status = 'FAILED' WHERE provider_ref = $1", o.Ref); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.ExpireOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := e.count(t, `SELECT count(*) FROM orders o JOIN payments p ON p.order_id = o.id
		WHERE o.id = $1 AND o.status = 'EXPIRED' AND p.status = 'FAILED'`, o.OrderID); n != 1 {
		t.Fatal("pembayaran FAILED ikut diubah atau order tidak EXPIRED")
	}
}
