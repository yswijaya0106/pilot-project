package db_test

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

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
	var n int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM schema_migrations").Scan(&n); err != nil || n != 1 {
		t.Fatalf("schema_migrations = %d baris (err %v), want 1", n, err)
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
