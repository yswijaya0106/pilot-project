package db_test

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/yswijaya0106/pilot-project/internal/platform/db"
	"github.com/yswijaya0106/pilot-project/internal/platform/db/dbtest"
	"github.com/yswijaya0106/pilot-project/migrations"
)

func TestMigrate_CreatesCatalogTablesAndIsIdempotent(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	if err := db.Migrate(ctx, pool, migrations.FS); err != nil {
		t.Fatalf("migrasi kedua: %v", err)
	}
	var n int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM schema_migrations WHERE version = '0001_catalog.sql'").Scan(&n); err != nil || n != 1 {
		t.Fatalf("schema_migrations 0001 = %d (err %v), want 1", n, err)
	}
	for _, table := range []string{"products", "stock"} {
		var exists bool
		if err := pool.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", table).Scan(&exists); err != nil || !exists {
			t.Errorf("tabel %s tidak ada (err %v)", table, err)
		}
	}
}

func TestMigrate_ConcurrentRunsApplyOnce(t *testing.T) {
	pool := dbtest.NewSchema(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	errs := make(chan error, 3)
	for range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- db.Migrate(ctx, pool, migrations.FS)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("migrasi paralel: %v", err)
		}
	}
	files, _ := fs.Glob(migrations.FS, "*.sql")
	var n int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM schema_migrations").Scan(&n); err != nil || n != len(files) {
		t.Fatalf("schema_migrations = %d baris (err %v), want %d (satu per file migrasi)", n, err, len(files))
	}
}

// Kunci migrasi dipegang lebih lama dari statement_timeout (instance lain sedang migrasi): Migrate menunggu, bukan
// gagal "canceling statement due to statement timeout" (gagal di CI PR #35). Setelahnya statement_timeout pool
// kembali ke nilai produksi.
func TestMigrate_WaitsForLockHeldLongerThanStatementTimeout(t *testing.T) {
	pool := dbtest.NewSchema(t)
	ctx := context.Background()
	holder := holdMigrationLock(t, pool)
	hold := time.Duration(db.StatementTimeoutMS)*time.Millisecond + 500*time.Millisecond
	released := make(chan struct{})
	go func() {
		defer close(released)
		time.Sleep(hold)
		if _, err := holder.Exec(ctx, "SELECT pg_advisory_unlock($1)", db.MigrationLockID); err != nil {
			_ = holder.Conn().Close(ctx) // kunci sesi tidak boleh tertinggal di pool untuk test lain
		}
		holder.Release()
	}()
	start := time.Now()
	err := db.Migrate(ctx, pool, migrations.FS)
	<-released
	if err != nil {
		t.Fatalf("migrasi saat kunci dipegang %s: %v", hold, err)
	}
	if waited := time.Since(start); waited < hold-100*time.Millisecond {
		t.Fatalf("Migrate selesai dalam %s, padahal kunci dipegang %s (tidak menunggu kunci?)", waited, hold)
	}
	assertPoolStatementTimeout(t, pool, "1s")
}

// holdMigrationLock mengambil kunci migrasi di satu koneksi pool. Kunci advisory berlaku per database, jadi paket test
// lain yang sedang migrasi paralel bisa memegangnya: tunggu dengan timeout sendiri, bukan statement_timeout 1 s pool.
// Bila gagal, koneksi ditutup dan dilepas sebelum t.Fatal; tanpa itu cleanup pool.Close menunggu selamanya (CI PR #37).
func holdMigrationLock(t *testing.T, pool *pgxpool.Pool) *pgxpool.Conn {
	t.Helper()
	ctx := context.Background()
	holder, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"SET statement_timeout = '2min'", "SELECT pg_advisory_lock(" + strconv.FormatInt(db.MigrationLockID, 10) + ")", "RESET statement_timeout"} {
		if _, err := holder.Exec(ctx, q); err != nil {
			_ = holder.Conn().Close(ctx)
			holder.Release()
			t.Fatalf("%s: %v", q, err)
		}
	}
	return holder
}

// assertPoolStatementTimeout memeriksa semua koneksi pool (MaxConns 10), termasuk koneksi migrasi yang kembali idle.
func assertPoolStatementTimeout(t *testing.T, pool *pgxpool.Pool, want string) {
	t.Helper()
	ctx := context.Background()
	conns := make([]*pgxpool.Conn, 0, 10)
	defer func() {
		for _, c := range conns {
			c.Release()
		}
	}()
	for range 10 {
		c, err := pool.Acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		conns = append(conns, c)
		var v string
		if err := c.QueryRow(ctx, "SHOW statement_timeout").Scan(&v); err != nil || v != want {
			t.Fatalf("statement_timeout koneksi pool = %q (err %v), ingin %s", v, err, want)
		}
	}
}

// TC-001-11 (AC-001-7), bagian database: stok tidak bisa negatif dan reserved tidak melebihi on_hand.
func TestTC001_11_StockConstraints(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	var id string
	err := pool.QueryRow(ctx, `INSERT INTO products (sku, name, description, price_amount, currency)
		VALUES ('P-001', 'Kopi', 'Kopi bubuk 250 g', 150000, 'IDR') RETURNING id`).Scan(&id)
	if err != nil {
		t.Fatalf("insert produk: %v", err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO stock (product_id, on_hand, reserved) VALUES ($1, 5, 2)", id); err != nil {
		t.Fatalf("insert stok valid: %v", err)
	}
	for name, q := range map[string]string{
		"reserved > on_hand": "UPDATE stock SET reserved = 6 WHERE product_id = $1",
		"on_hand negatif":    "UPDATE stock SET on_hand = -1, reserved = 0 WHERE product_id = $1",
		"reserved negatif":   "UPDATE stock SET reserved = -1 WHERE product_id = $1",
	} {
		_, err := pool.Exec(ctx, q, id)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
			t.Errorf("%s: err = %v, want check_violation (23514)", name, err)
		}
	}
	_, err = pool.Exec(ctx, `INSERT INTO products (sku, name, description, price_amount, currency)
		VALUES ('P-002', 'Teh', '', 10000, 'USD')`)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
		t.Errorf("mata uang USD: err = %v, want check_violation (hanya IDR)", err)
	}
}

func TestOpen_AppliesLimitsAndTimeouts(t *testing.T) {
	pool, err := db.Open(context.Background(), db.Options{URL: dbtest.URL(t), MaxConns: 7})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer pool.Close()
	if got := pool.Config().MaxConns; got != 7 {
		t.Errorf("MaxConns = %d, want 7", got)
	}
	var st string
	if err := pool.QueryRow(context.Background(), "SHOW statement_timeout").Scan(&st); err != nil || st != "1s" {
		t.Errorf("statement_timeout = %q (err %v), want 1s", st, err)
	}
}

func TestOpen_RejectsInvalidOptions(t *testing.T) {
	for name, opt := range map[string]db.Options{
		"URL kosong":      {URL: "", MaxConns: 10},
		"MaxConns nol":    {URL: "postgres://x@127.0.0.1:1/x", MaxConns: 0},
		"MaxConns > 50":   {URL: "postgres://x@127.0.0.1:1/x", MaxConns: 51},
		"URL tidak valid": {URL: "::bukan-url::", MaxConns: 10},
	} {
		if _, err := db.Open(context.Background(), opt); err == nil {
			t.Errorf("%s: error = nil, want error", name)
		}
	}
}

// TC-001-17 (AC-001-11): /readyz 200 → 503 saat database tidak bisa dihubungi → 200 setelah pulih.
func TestTC001_17_ReadyzReflectsDatabase(t *testing.T) {
	target := dbtest.URL(t)
	u, err := url.Parse(target)
	if err != nil {
		t.Fatal(err)
	}
	proxy := newToggleProxy(t, u.Host)
	u.Host = proxy.addr()

	pool, err := db.Open(context.Background(), db.Options{URL: u.String(), MaxConns: 2})
	if err != nil {
		t.Fatalf("Open lewat proxy: %v", err)
	}
	defer pool.Close()
	h := db.ReadyHandler(pool)

	if code := status(h); code != http.StatusOK {
		t.Fatalf("readyz awal = %d, want 200", code)
	}
	proxy.setDown(true)
	if code := status(h); code != http.StatusServiceUnavailable {
		t.Fatalf("readyz saat DB mati = %d, want 503", code)
	}
	proxy.setDown(false)
	deadline := time.Now().Add(5 * time.Second)
	for status(h) != http.StatusOK {
		if time.Now().After(deadline) {
			t.Fatal("readyz tidak kembali 200 dalam 5 detik setelah DB pulih")
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func status(h http.Handler) int {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	return rec.Code
}

// toggleProxy meneruskan TCP ke PostgreSQL dan bisa "dimatikan": semua koneksi diputus dan koneksi baru ditolak.
type toggleProxy struct {
	ln     net.Listener
	target string
	mu     sync.Mutex
	down   bool
	conns  map[net.Conn]struct{}
}

func newToggleProxy(t *testing.T, target string) *toggleProxy {
	t.Helper()
	var lc net.ListenConfig
	ln, err := lc.Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &toggleProxy{ln: ln, target: target, conns: map[net.Conn]struct{}{}}
	t.Cleanup(func() { _ = ln.Close(); p.setDown(true) })
	go p.serve()
	return p
}

func (p *toggleProxy) addr() string { return p.ln.Addr().String() }

func (p *toggleProxy) setDown(down bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.down = down
	if down {
		for c := range p.conns {
			_ = c.Close()
		}
		clear(p.conns)
	}
}

func (p *toggleProxy) track(cs ...net.Conn) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.down {
		return false
	}
	for _, c := range cs {
		p.conns[c] = struct{}{}
	}
	return true
}

func (p *toggleProxy) serve() {
	for {
		client, err := p.ln.Accept()
		if err != nil {
			return
		}
		go p.handle(client)
	}
}

func (p *toggleProxy) handle(client net.Conn) {
	var d net.Dialer
	server, err := d.DialContext(context.Background(), "tcp", p.target)
	if err != nil {
		_ = client.Close()
		return
	}
	if !p.track(client, server) {
		_ = client.Close()
		_ = server.Close()
		return
	}
	go func() { _, _ = io.Copy(server, client); _ = server.Close() }()
	_, _ = io.Copy(client, server)
	_ = client.Close()
}

func TestMigrate_FailedMigrationRollsBack(t *testing.T) {
	pool := dbtest.NewSchema(t)
	ctx := context.Background()
	bad := fstest.MapFS{
		"0001_ok.sql":     {Data: []byte("CREATE TABLE a (id int);")},
		"0002_broken.sql": {Data: []byte("CREATE TABLE b (id int); SELECT * FROM tabel_tidak_ada;")},
	}
	if err := db.Migrate(ctx, pool, bad); err == nil {
		t.Fatal("Migrate dengan SQL rusak: error = nil")
	}
	var applied []string
	rows, err := pool.Query(ctx, "SELECT version FROM schema_migrations ORDER BY version")
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			t.Fatal(err)
		}
		applied = append(applied, v)
	}
	if len(applied) != 1 || applied[0] != "0001_ok.sql" {
		t.Fatalf("migrasi tercatat = %v, want hanya 0001_ok.sql", applied)
	}
	var bExists bool
	if err := pool.QueryRow(ctx, "SELECT to_regclass('b') IS NOT NULL").Scan(&bExists); err != nil || bExists {
		t.Fatalf("tabel b dari migrasi gagal tetap ada (err %v); transaksi tidak di-rollback", err)
	}
}

func TestMigrate_RejectsEmptyFile(t *testing.T) {
	pool := dbtest.NewSchema(t)
	if err := db.Migrate(context.Background(), pool, fstest.MapFS{"0001_empty.sql": {Data: []byte("  \n")}}); err == nil {
		t.Fatal("Migrate file kosong: error = nil")
	}
}

// Migrasi 0002 (spec 002): constraint keranjang/order dan riwayat status append-only.
func TestMigration0002_CartOrderConstraints(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	var productID, cartID, orderID string
	mustScan(t, pool.QueryRow(ctx, `INSERT INTO products (sku, name, price_amount) VALUES ('P-001', 'Kopi', 150000) RETURNING id`), &productID)
	mustScan(t, pool.QueryRow(ctx, `INSERT INTO carts (token_hash) VALUES (sha256('t1')) RETURNING id`), &cartID)

	checkViolation(t, pool, "kuantitas 0", "INSERT INTO cart_items (cart_id, product_id, quantity) VALUES ($1, $2, 0)", cartID, productID)
	checkViolation(t, pool, "kuantitas 11", "INSERT INTO cart_items (cart_id, product_id, quantity) VALUES ($1, $2, 11)", cartID, productID)
	checkViolation(t, pool, "status keranjang tidak dikenal", "UPDATE carts SET status = 'LOST' WHERE id = $1", cartID)
	if _, err := pool.Exec(ctx, "INSERT INTO cart_items (cart_id, product_id, quantity) VALUES ($1, $2, 10)", cartID, productID); err != nil {
		t.Fatalf("kuantitas 10: %v", err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO carts (token_hash) VALUES (sha256('t1'))"); err == nil {
		t.Error("token_hash duplikat diterima")
	}

	mustScan(t, pool.QueryRow(ctx, `INSERT INTO orders (cart_id, total_amount, customer_name, customer_email, customer_phone, shipping_address, expires_at)
		VALUES ($1, 1500000, 'Budi Uji', 'budi.uji@example.test', '+6281200000001', 'Jl. Contoh No. 1, Jakarta', now() + interval '15 minutes')
		RETURNING id`, cartID), &orderID)
	checkViolation(t, pool, "status order tidak dikenal", "UPDATE orders SET status = 'SHIPPED' WHERE id = $1", orderID)
	checkViolation(t, pool, "mata uang selain IDR", "UPDATE orders SET currency = 'USD' WHERE id = $1", orderID)
	if _, err := pool.Exec(ctx, `INSERT INTO orders (cart_id, total_amount, customer_name, customer_email, customer_phone, shipping_address, expires_at)
		VALUES ($1, 1, 'x', 'x@example.test', '+6281200000001', 'Jl. Contoh No. 1', now())`, cartID); err == nil {
		t.Error("order kedua untuk keranjang yang sama diterima (cart_id harus unik)")
	}

	// TC-002-26 (AC-002-13): riwayat status append-only.
	if _, err := pool.Exec(ctx, "INSERT INTO order_status_history (order_id, from_status, to_status, reason) VALUES ($1, NULL, 'PENDING_PAYMENT', 'checkout')", orderID); err != nil {
		t.Fatalf("insert riwayat: %v", err)
	}
	for name, q := range map[string]string{
		"UPDATE": "UPDATE order_status_history SET reason = 'diubah' WHERE order_id = $1",
		"DELETE": "DELETE FROM order_status_history WHERE order_id = $1",
	} {
		if _, err := pool.Exec(ctx, q, orderID); err == nil || !strings.Contains(err.Error(), "append-only") {
			t.Errorf("%s riwayat: err = %v, want ditolak trigger append-only", name, err)
		}
	}
}

func mustScan(t *testing.T, row interface{ Scan(...any) error }, dst *string) {
	t.Helper()
	if err := row.Scan(dst); err != nil {
		t.Fatalf("scan: %v", err)
	}
}

func checkViolation(t *testing.T, pool interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}, name, q string, args ...any) {
	t.Helper()
	_, err := pool.Exec(context.Background(), q, args...)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
		t.Errorf("%s: err = %v, want check_violation (23514)", name, err)
	}
}

// Migrasi 0004 (spec 003): satu pembayaran aktif per order, status dan provider_ref terjaga.
func TestMigration0004_PaymentConstraints(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	var cartID, orderID string
	mustScan(t, pool.QueryRow(ctx, `INSERT INTO carts (token_hash) VALUES (sha256('t1')) RETURNING id`), &cartID)
	mustScan(t, pool.QueryRow(ctx, `INSERT INTO orders (cart_id, total_amount, customer_name, customer_email, customer_phone, shipping_address, expires_at)
		VALUES ($1, 1000, 'Budi Uji', 'budi.uji@example.test', '+6281200000001', 'Jl. Contoh No. 1, Jakarta', now()) RETURNING id`, cartID), &orderID)
	ins := func(ref, status string) error {
		_, err := pool.Exec(ctx, "INSERT INTO payments (order_id, provider_ref, amount, status) VALUES ($1, $2, 1000, $3)", orderID, ref, status)
		return err
	}
	if err := ins("fp_aaaaaaaaaaaaaaaaaaaaaa", "PENDING"); err != nil {
		t.Fatalf("pembayaran pertama: %v", err)
	}
	if err := ins("fp_bbbbbbbbbbbbbbbbbbbbbb", "PENDING"); err == nil {
		t.Error("pembayaran PENDING kedua untuk order yang sama diterima")
	}
	if err := ins("fp_cccccccccccccccccccccc", "FAILED"); err != nil {
		t.Errorf("pembayaran FAILED tambahan ditolak: %v", err)
	}
	if err := ins("fp_aaaaaaaaaaaaaaaaaaaaaa", "FAILED"); err == nil {
		t.Error("provider_ref duplikat diterima")
	}
	checkViolation(t, pool, "status tidak dikenal", "UPDATE payments SET status = 'REFUNDED' WHERE provider_ref = 'fp_cccccccccccccccccccccc'")
	if _, err := pool.Exec(ctx, "INSERT INTO webhook_events (event_id, result) VALUES ('evt-1', 'PROCESSED')"); err != nil {
		t.Fatalf("webhook_events: %v", err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO webhook_events (event_id, result) VALUES ('evt-1', 'PROCESSED')"); err == nil {
		t.Error("event_id duplikat diterima")
	}
	// Review security T2 saran 1: key COMPLETED tanpa respons tersimpan tidak boleh ada (replay ambigu).
	checkViolation(t, pool, "idempotency COMPLETED tanpa body", "INSERT INTO idempotency_keys (cart_id, key, request_hash, status) VALUES ('"+cartID+"', 'kunci-0001', sha256('x'), 'COMPLETED')")
	checkViolation(t, pool, "result webhook tidak dikenal", "INSERT INTO webhook_events (event_id, result) VALUES ('evt-2', 'processd')")
}

// Review security T3 temuan 2: webhook_events menyimpan jumlah & mata uang dari event (untuk refund CS).
func TestMigration0005_WebhookAmount(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, "INSERT INTO webhook_events (event_id, result, amount, currency) VALUES ('evt-a', 'MISMATCH', 299999, 'IDR')"); err != nil {
		t.Fatalf("kolom amount/currency: %v", err)
	}
	checkViolation(t, pool, "amount negatif", "INSERT INTO webhook_events (event_id, result, amount, currency) VALUES ('evt-b', 'MISMATCH', -1, 'IDR')")
}

// Migrasi 0006 (spec 004): batasan keluhan dan riwayat append-only (TC-004-22).
func TestMigration0006_ComplaintConstraints(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	var cartID, orderID, cid string
	mustScan(t, pool.QueryRow(ctx, `INSERT INTO carts (token_hash) VALUES (sha256('t6')) RETURNING id`), &cartID)
	mustScan(t, pool.QueryRow(ctx, `INSERT INTO orders (cart_id, total_amount, customer_name, customer_email, customer_phone, shipping_address, expires_at)
		VALUES ($1, 1000, 'Budi Uji', 'budi.uji@example.test', '+6281200000001', 'Jl. Contoh No. 1, Jakarta', now()) RETURNING id`, cartID), &orderID)
	mustScan(t, pool.QueryRow(ctx, `INSERT INTO complaints (order_id, message, trace_id) VALUES ($1, 'paket belum sampai', 'trace-1') RETURNING id`, orderID), &cid)
	checkViolation(t, pool, "pesan terlalu pendek", "INSERT INTO complaints (order_id, message) VALUES ('"+orderID+"', 'pendek')")
	checkViolation(t, pool, "status tidak dikenal", "UPDATE complaints SET status = 'SELESAI' WHERE id = '"+cid+"'")
	checkViolation(t, pool, "CLASSIFIED tanpa hasil", "UPDATE complaints SET status = 'CLASSIFIED' WHERE id = '"+cid+"'")
	checkViolation(t, pool, "PERLU_TRIASE tanpa alasan", "UPDATE complaints SET status = 'PERLU_TRIASE' WHERE id = '"+cid+"'")
	checkViolation(t, pool, "kategori tidak dikenal", "UPDATE complaints SET status = 'CLASSIFIED', category = 'PENIPUAN', priority = 'TINGGI', confidence = 0.9, summary = 'x' WHERE id = '"+cid+"'")
	checkViolation(t, pool, "keyakinan > 1", "UPDATE complaints SET status = 'CLASSIFIED', category = 'PEMBAYARAN', priority = 'TINGGI', confidence = 1.5, summary = 'x' WHERE id = '"+cid+"'")
	if _, err := pool.Exec(ctx, `UPDATE complaints SET status = 'CLASSIFIED', category = 'PEMBAYARAN', priority = 'TINGGI', confidence = 0.9, summary = 'ringkas' WHERE id = $1`, cid); err != nil {
		t.Fatalf("CLASSIFIED lengkap ditolak: %v", err)
	}
	// Review security T1 (P4): invarian status ↔ hasil dan pasangan sewa dijaga database.
	checkViolation(t, pool, "triase dengan hasil", "UPDATE complaints SET status = 'PERLU_TRIASE', triage_reason = 'PII_IN_OUTPUT' WHERE id = '"+cid+"'")
	checkViolation(t, pool, "CLASSIFIED dengan alasan triase", "UPDATE complaints SET triage_reason = 'LOW_CONFIDENCE' WHERE id = '"+cid+"'")
	checkViolation(t, pool, "sewa setengah", "UPDATE complaints SET lease_token = gen_random_uuid() WHERE id = '"+cid+"'")
	if _, err := pool.Exec(ctx, `INSERT INTO complaint_status_history (complaint_id, from_status, to_status, reason) VALUES ($1, 'RECEIVED', 'CLASSIFIED', 'classified')`, cid); err != nil {
		t.Fatalf("riwayat: %v", err)
	}
	for _, q := range []string{"UPDATE complaint_status_history SET reason = 'x'", "DELETE FROM complaint_status_history"} {
		if _, err := pool.Exec(ctx, q); err == nil {
			t.Errorf("riwayat bisa diubah: %s", q)
		}
	}
}
