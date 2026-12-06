package payment_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/yswijaya0106/pilot-project/internal/payment"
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
	var paid, late int
	for round := range 10 {
		// Subtest per putaran: pool DB-nya ditutup di akhir putaran (10 pool sekaligus menghabiskan max_connections).
		t.Run(fmt.Sprintf("putaran-%d", round), func(t *testing.T) {
			p, l := raceRound(t, round)
			paid, late = paid+p, late+l
		})
	}
	// Review security T4 saran 2: kedua cabang balapan harus benar-benar terjadi, bukan lolos secara vakum.
	if paid == 0 || late == 0 {
		t.Fatalf("interleaving tidak teruji: PAID %d, PAID_LATE %d dalam 10 putaran", paid, late)
	}
}

// raceRound: 50 order tepat kedaluwarsa. Order 0–24 dipegang transaksi lain (seperti webhook yang sedang berjalan)
// selama job → job harus melewatinya → webhooknya (dikirim setelah kunci dilepas) pasti PAID. Order 25–39: webhook berpacu sungguhan dengan job. Order 40–49:
// webhook setelah job → pasti PAID_LATE. Dengan begitu kedua cabang teruji di setiap putaran (review security T4
// saran 2: tanpa partisi, satu pihak selalu menang dan balapan teruji secara vakum).
func raceRound(t *testing.T, round int) (paid, late int) {
	e := newEnv(t)
	// Order 40–49 memakai produk sendiri: webhook 25–39 yang sedang menjual produk A memegang baris stoknya, sehingga
	// job (dengan benar) melewati semua order produk A pada putaran ini (stock_busy).
	pid, pidB := e.product(t, "RACE", 1000), e.product(t, "RACE-B", 1000)
	exp := time.Now().Add(-time.Millisecond)
	orders := append(e.seedOrders(t, pid, 40, 1, exp), e.seedOrders(t, pidB, 10, 1, exp)...)
	onHand0, reserved0 := e.stockTotal(t, pid, pidB)
	ctx := context.Background()
	held := e.holdOrders(t, orders[:25])
	var wg sync.WaitGroup
	var retries atomic.Int32
	webhook := func(i int, o seeded) {
		defer wg.Done()
		rec, n := e.sendRetrying(t, event{EventID: o.Ref + "-evt", ProviderRef: o.Ref, Status: "PAID", Amount: 1000, Currency: "IDR"})
		retries.Add(int32(n))
		if rec.Code != http.StatusOK {
			t.Errorf("putaran %d webhook %d: %d %s", round, i, rec.Code, rec.Body.String())
		}
	}
	jobDone := make(chan struct{})
	go func() {
		defer close(jobDone)
		if _, err := e.svc.ExpireOnce(ctx); err != nil {
			t.Errorf("putaran %d job: %v", round, err)
		}
	}()
	for i := 25; i < 40; i++ {
		wg.Add(1)
		go webhook(i, orders[i])
	}
	<-jobDone
	_ = held.Rollback(ctx) // job sudah melewati order 0–24 (SKIP LOCKED); webhooknya sekarang menemukan PENDING_PAYMENT
	for i, o := range orders {
		if i < 25 || i >= 40 {
			wg.Add(1)
			go webhook(i, o)
		}
	}
	wg.Wait()
	// Sisa order yang dilewati job (SKIP LOCKED saat webhook memegang kuncinya) sudah PAID; putaran berikutnya 0.
	if _, err := e.svc.ExpireOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	checkRetries(t, round, int(retries.Load()))
	paid, late = e.checkRaceOutcome(t, round, onHand0, reserved0, pid, pidB)
	return paid, late
}

// checkRaceOutcome: setiap order tepat satu status akhir, kedua cabang terjadi, stok konsisten dengan status akhir.
func (e env) checkRaceOutcome(t *testing.T, round, onHand0, reserved0 int, pids ...string) (paid, late int) {
	t.Helper()
	paid = e.count(t, `SELECT count(*) FROM orders o JOIN payments p ON p.order_id = o.id WHERE o.status = 'PAID' AND p.status = 'PAID'`)
	late = e.count(t, `SELECT count(*) FROM orders o JOIN payments p ON p.order_id = o.id WHERE o.status = 'EXPIRED' AND p.status = 'PAID_LATE'`)
	if paid < 25 || late < 10 || paid+late != 50 {
		t.Fatalf("putaran %d: PAID %d (ingin ≥ 25), PAID_LATE %d (ingin ≥ 10), jumlah ingin 50", round, paid, late)
	}
	onHand, reserved := e.stockTotal(t, pids...)
	if onHand != onHand0-paid || reserved != reserved0-50 {
		t.Fatalf("putaran %d: stok (%d,%d) → (%d,%d), paid %d", round, onHand0, reserved0, onHand, reserved, paid)
	}
	return paid, late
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

// lockStock memegang kunci baris stok produk di transaksi lain (seperti checkout) selama hold.
func (e env) lockStock(t *testing.T, pid string, hold time.Duration) <-chan struct{} {
	t.Helper()
	ctx := context.Background()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "SELECT 1 FROM stock WHERE product_id = $1 FOR UPDATE", pid); err != nil {
		t.Fatal(err)
	}
	released := make(chan struct{})
	go func() {
		time.Sleep(hold)
		_ = tx.Rollback(ctx)
		close(released)
	}()
	return released
}

// Review security T4 temuan 1 & 3: stok sibuk (checkout) tidak menghentikan putaran: order produk itu dilewati,
// order lain tetap kedaluwarsa, pembersihan tetap jalan, dan job tidak menunggu kunci stok.
func TestExpiryContinuesWhenStockBusy(t *testing.T) {
	e := newEnv(t)
	hot, cold := e.product(t, "HOT", 100), e.product(t, "COLD", 100)
	hotOrder := e.seedOrders(t, hot, 1, 1, time.Now().Add(-2*time.Minute))[0] // tertua
	coldOrder := e.seedOrders(t, cold, 1, 1, time.Now().Add(-time.Minute))[0]
	e.placeOrder(t, "P-KEY", 1000, 1) // satu key idempotency (checkout)
	if _, err := e.pool.Exec(context.Background(), "UPDATE idempotency_keys SET created_at = now() - interval '25 hours'"); err != nil {
		t.Fatal(err)
	}
	released := e.lockStock(t, hot, 2*time.Second)
	began := time.Now()
	stats, err := e.svc.ExpireOnce(context.Background())
	elapsed := time.Since(began)
	checkSkipped(t, stats, err, 1, hotOrder.OrderID, "stock_busy")
	if stats.KeysDeleted != 1 {
		t.Fatalf("pembersihan tidak jalan: %+v", stats)
	}
	if elapsed > 300*time.Millisecond {
		t.Fatalf("job menunggu kunci stok %v", elapsed)
	}
	if n := e.count(t, "SELECT count(*) FROM orders WHERE id = $1 AND status = 'EXPIRED'", coldOrder.OrderID); n != 1 {
		t.Fatal("order produk lain tidak kedaluwarsa")
	}
	<-released
	if stats, err := e.svc.ExpireOnce(context.Background()); err != nil || stats.Expired != 1 {
		t.Fatalf("setelah stok bebas: %+v, %v", stats, err)
	}
}

// Review security T4 temuan 2: order yang stoknya tidak bisa dilepas (reserved bergeser) dikarantina tiap putaran,
// bukan memblokir order lain selamanya.
func TestExpiryQuarantinesInconsistentStock(t *testing.T) {
	e := newEnv(t)
	bad, good := e.product(t, "BAD", 100), e.product(t, "GOOD", 100)
	badOrder := e.seedOrders(t, bad, 1, 2, time.Now().Add(-2*time.Minute))[0]
	goodOrder := e.seedOrders(t, good, 1, 2, time.Now().Add(-time.Minute))[0]
	if _, err := e.pool.Exec(context.Background(), "UPDATE stock SET reserved = 0 WHERE product_id = $1", bad); err != nil {
		t.Fatal(err)
	}
	for round := range 2 {
		stats, err := e.svc.ExpireOnce(context.Background())
		if err != nil || len(stats.Skipped) != 1 || stats.Skipped[0].OrderID != badOrder.OrderID || stats.Skipped[0].Reason != "stock_inconsistent" {
			t.Fatalf("putaran %d: %+v, %v", round, stats, err)
		}
	}
	if n := e.count(t, "SELECT count(*) FROM orders WHERE id = $1 AND status = 'EXPIRED'", goodOrder.OrderID); n != 1 {
		t.Fatal("order baik terblokir order rusak")
	}
	if n := e.count(t, "SELECT count(*) FROM orders WHERE id = $1 AND status = 'PENDING_PAYMENT'", badOrder.OrderID); n != 1 {
		t.Fatal("order rusak berubah")
	}
}

// Review security T4 temuan 3: webhook PAID yang tiba saat job berjalan di tengah kontensi stok checkout → 200
// (AC-003-11: tanpa 5xx); job tidak memegang kunci order sambil menunggu stok.
func TestWebhookNotBlockedByJobDuringStockContention(t *testing.T) {
	e := newEnv(t)
	p, ref := e.pending(t, "XY", 1000, 1)
	if _, err := e.pool.Exec(context.Background(), "UPDATE orders SET expires_at = now() - interval '1 second' WHERE id = $1", p.OrderID); err != nil {
		t.Fatal(err)
	}
	released := e.lockStock(t, p.ProductID, 400*time.Millisecond)
	jobDone := make(chan struct{})
	go func() {
		defer close(jobDone)
		if _, err := e.svc.ExpireOnce(context.Background()); err != nil {
			t.Errorf("job: %v", err)
		}
	}()
	time.Sleep(30 * time.Millisecond)
	rec := e.send(t, event{"evt-kontensi", ref, "PAID", 1000, "IDR"})
	<-jobDone
	<-released
	if rec.Code != http.StatusOK {
		t.Fatalf("webhook saat job + kontensi stok: %d %s", rec.Code, rec.Body.String())
	}
}

// Review security T4 temuan 1 & saran 5: batch gagal (kunci di luar protokol) → gagal cepat lewat lock_timeout,
// pembersihan idempotency tetap jalan, error memuat SQLSTATE untuk diagnosis.
func TestExpiryBatchErrorStillCleansUpFast(t *testing.T) {
	e := newEnv(t)
	pid := e.product(t, "EXP", 100)
	o := e.seedOrders(t, pid, 1, 1, time.Now().Add(-time.Minute))[0]
	e.placeOrder(t, "P-KEY", 1000, 1)
	ctx := context.Background()
	if _, err := e.pool.Exec(ctx, "UPDATE idempotency_keys SET created_at = now() - interval '25 hours'"); err != nil {
		t.Fatal(err)
	}
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SELECT 1 FROM payments WHERE provider_ref = $1 FOR UPDATE", o.Ref); err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	stats, err := e.svc.ExpireOnce(ctx)
	if err == nil || !strings.Contains(err.Error(), "55P03") {
		t.Fatalf("err = %v, ingin lock_timeout dengan SQLSTATE", err)
	}
	if d := time.Since(began); d >= 900*time.Millisecond {
		t.Fatalf("menunggu %v: lock_timeout tidak berlaku", d)
	}
	if stats.KeysDeleted != 1 {
		t.Fatalf("pembersihan tidak jalan saat expiry gagal: %+v", stats)
	}
}

// checkSkipped: putaran sukses dengan expired order kedaluwarsa dan tepat satu order dilewati karena reason.
func checkSkipped(t *testing.T, stats payment.ExpiryStats, err error, expired int, orderID, reason string) {
	t.Helper()
	if err != nil || stats.Expired != expired || len(stats.Skipped) != 1 {
		t.Fatalf("ExpireOnce = %+v, %v", stats, err)
	}
	if s := stats.Skipped[0]; s.OrderID != orderID || s.Reason != reason {
		t.Fatalf("skipped = %+v, ingin %s %s", s, orderID, reason)
	}
}

// stockTotal menjumlahkan on_hand dan reserved beberapa produk.
func (e env) stockTotal(t *testing.T, pids ...string) (onHand, reserved int) {
	t.Helper()
	for _, pid := range pids {
		o, r := e.stockLevel(t, pid)
		onHand, reserved = onHand+o, reserved+r
	}
	return onHand, reserved
}

// holdOrders memegang FOR NO KEY UPDATE atas order (seperti webhook yang sedang berjalan); Rollback melepasnya.
func (e env) holdOrders(t *testing.T, orders []seeded) pgx.Tx {
	t.Helper()
	ctx := context.Background()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range orders {
		if _, err := tx.Exec(ctx, "SELECT 1 FROM orders WHERE id = $1 FOR NO KEY UPDATE", o.OrderID); err != nil {
			t.Fatal(err)
		}
	}
	return tx
}

// Batch penuh yang semuanya dilewati (stok sibuk) tidak dipilih ulang tanpa henti: putaran selesai dengan semua order
// tercatat di Skipped (daftar exclude per putaran).
func TestExpiryTerminatesWhenFullBatchSkipped(t *testing.T) {
	e := newEnv(t)
	hot := e.product(t, "HOT", 1000)
	e.seedOrders(t, hot, 150, 1, time.Now().Add(-time.Minute))
	released := e.lockStock(t, hot, 3*time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	stats, err := e.svc.ExpireOnce(ctx)
	if err != nil || stats.Expired != 0 || len(stats.Skipped) != 150 {
		t.Fatalf("ExpireOnce = expired %d, skipped %d, err %v", stats.Expired, len(stats.Skipped), err)
	}
	<-released
}

// TC-003-22 (AC-003-14): 1.000 order kedaluwarsa (50 produk) habis dalam satu putaran ≤ 5 detik.
func TestTC003_22_ExpiryPerformance(t *testing.T) {
	e := newEnv(t)
	for i := range 50 {
		e.seedOrders(t, e.product(t, fmt.Sprintf("PERF-%02d", i), 1000), 20, 1, time.Now().Add(-time.Minute))
	}
	began := time.Now()
	stats, err := e.svc.ExpireOnce(context.Background())
	elapsed := time.Since(began)
	if err != nil || stats.Expired != 1000 || len(stats.Skipped) != 0 {
		t.Fatalf("ExpireOnce = expired %d, skipped %d, err %v", stats.Expired, len(stats.Skipped), err)
	}
	if elapsed > 5*time.Second {
		t.Fatalf("1.000 order butuh %v, batas 5 s", elapsed)
	}
	t.Logf("1.000 order kedaluwarsa dalam %v", elapsed)
	if n := e.count(t, "SELECT count(*) FROM orders WHERE status = 'EXPIRED'"); n != 1000 {
		t.Fatalf("EXPIRED = %d", n)
	}
}

// sendRetrying mengirim ulang webhook dengan event yang sama selama respons 503 (maks 3 retry), seperti penyedia
// sungguhan: 503 (kunci sibuk > lock_timeout di runner lambat) aman diulang (keputusan PO 2026-12-06).
func (e env) sendRetrying(t *testing.T, ev event) (*httptest.ResponseRecorder, int) {
	t.Helper()
	rec := e.send(t, ev)
	n := 0
	for ; rec.Code == http.StatusServiceUnavailable && n < 3; n++ {
		time.Sleep(time.Duration(50*(n+1)) * time.Millisecond)
		rec = e.send(t, ev)
	}
	return rec, n
}

// checkRetries: deadlock juga tampil sebagai 503 (lock_timeout < deadlock_timeout), dan properti tanpa deadlock
// dijaga stock.TestLockOrderedLocksInProductIDOrder. Di sini deadlock sistematis tetap ketahuan lewat batas retry.
func checkRetries(t *testing.T, round, retries int) {
	t.Helper()
	if retries > 0 {
		t.Logf("putaran %d: %d retry 503", round, retries)
	}
	if retries > 25 {
		t.Fatalf("putaran %d: %d retry 503 dari 50 webhook, curigai urutan kunci", round, retries)
	}
}
