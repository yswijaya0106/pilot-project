package stock_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/yswijaya0106/pilot-project/internal/platform/db/dbtest"
	"github.com/yswijaya0106/pilot-project/internal/stock"
)

func product(t *testing.T, pool *pgxpool.Pool, sku string, onHand, reserved int) string {
	t.Helper()
	var id string
	if err := pool.QueryRow(context.Background(), `INSERT INTO products (sku, name, price_amount) VALUES ($1, $1, 1000) RETURNING id`, sku).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(context.Background(), "INSERT INTO stock (product_id, on_hand, reserved) VALUES ($1, $2, $3)", id, onHand, reserved); err != nil {
		t.Fatal(err)
	}
	return id
}

func level(t *testing.T, pool *pgxpool.Pool, id string) stock.Level {
	t.Helper()
	var l stock.Level
	if err := pool.QueryRow(context.Background(), "SELECT on_hand, reserved FROM stock WHERE product_id = $1", id).Scan(&l.OnHand, &l.Reserved); err != nil {
		t.Fatal(err)
	}
	return l
}

func inTx(t *testing.T, pool *pgxpool.Pool, fn func(pgx.Tx) error) error {
	t.Helper()
	return pgx.BeginFunc(context.Background(), pool, fn)
}

func TestAvailable(t *testing.T) {
	for _, c := range []struct {
		l    stock.Level
		want int
	}{{stock.Level{OnHand: 5, Reserved: 2}, 3}, {stock.Level{OnHand: 2, Reserved: 2}, 0}, {stock.Level{OnHand: 1, Reserved: 3}, 0}} {
		if got := c.l.Available(); got != c.want {
			t.Errorf("%+v.Available() = %d, want %d", c.l, got, c.want)
		}
	}
}

func TestLockOrderedReturnsLevels(t *testing.T) {
	pool := dbtest.New(t)
	a, b := product(t, pool, "A", 5, 2), product(t, pool, "B", 1, 0)
	err := inTx(t, pool, func(tx pgx.Tx) error {
		got, err := stock.LockOrdered(context.Background(), tx, []string{b, a, "0b9a4f3e-8a2c-4d1e-9f00-1234567890ab"})
		if err != nil {
			return err
		}
		if len(got) != 2 || got[a] != (stock.Level{OnHand: 5, Reserved: 2}) || got[b] != (stock.Level{OnHand: 1, Reserved: 0}) {
			return fmt.Errorf("levels = %+v", got)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestReserveReleaseSell(t *testing.T) {
	pool := dbtest.New(t)
	a, b := product(t, pool, "A", 10, 0), product(t, pool, "B", 10, 0)
	ctx := context.Background()
	steps := []struct {
		name string
		fn   func(context.Context, pgx.Tx, []stock.Line) error
		want stock.Level
	}{
		{"reserve 3", stock.Reserve, stock.Level{OnHand: 10, Reserved: 3}},
		{"release 3", stock.Release, stock.Level{OnHand: 10, Reserved: 0}},
		{"reserve 3", stock.Reserve, stock.Level{OnHand: 10, Reserved: 3}},
		{"sell 3", stock.Sell, stock.Level{OnHand: 7, Reserved: 0}},
	}
	for _, st := range steps {
		err := inTx(t, pool, func(tx pgx.Tx) error {
			if _, err := stock.LockOrdered(ctx, tx, []string{a, b}); err != nil {
				return err
			}
			return st.fn(ctx, tx, []stock.Line{{ProductID: a, Quantity: 3}, {ProductID: b, Quantity: 3}})
		})
		if err != nil {
			t.Fatalf("%s: %v", st.name, err)
		}
		if la, lb := level(t, pool, a), level(t, pool, b); la != st.want || lb != st.want {
			t.Fatalf("%s: A=%+v B=%+v, want %+v", st.name, la, lb, st.want)
		}
	}
}

func TestReleaseOrSellMoreThanReservedFails(t *testing.T) {
	pool := dbtest.New(t)
	a := product(t, pool, "A", 10, 1)
	for name, fn := range map[string]func(context.Context, pgx.Tx, []stock.Line) error{"release": stock.Release, "sell": stock.Sell} {
		err := inTx(t, pool, func(tx pgx.Tx) error {
			if _, err := stock.LockOrdered(context.Background(), tx, []string{a}); err != nil {
				return err
			}
			return fn(context.Background(), tx, []stock.Line{{ProductID: a, Quantity: 2}})
		})
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
			t.Errorf("%s 2 dari reserved 1: err = %v, want check_violation", name, err)
		}
	}
	if l := level(t, pool, a); l != (stock.Level{OnHand: 10, Reserved: 1}) {
		t.Fatalf("stok berubah setelah kegagalan: %+v", l)
	}
}

// Kunci berurutan: dua transaksi yang meminta produk dalam urutan terbalik tidak pernah deadlock.
func TestLockOrderedNoDeadlockWithReversedInput(t *testing.T) {
	pool := dbtest.New(t)
	var ids []string
	for i := range 5 {
		ids = append(ids, product(t, pool, fmt.Sprintf("P-%d", i), 1000, 0))
	}
	reversed := make([]string, len(ids))
	for i := range ids {
		reversed[i] = ids[len(ids)-1-i]
	}
	var wg sync.WaitGroup
	errs := make(chan error, 40)
	for i := range 40 {
		order := ids
		if i%2 == 1 {
			order = reversed
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- reserveOneEach(t, pool, order)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("transaksi gagal (deadlock/timeout?): %v", err)
		}
	}
	for _, id := range ids {
		if l := level(t, pool, id); l.Reserved != 40 {
			t.Fatalf("reserved = %d, want 40", l.Reserved)
		}
	}
}

// reserveOneEach mengunci produk dalam urutan input lewat LockOrdered lalu memesan 1 unit masing-masing.
func reserveOneEach(t *testing.T, pool *pgxpool.Pool, order []string) error {
	t.Helper()
	return inTx(t, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(context.Background(), "SET LOCAL lock_timeout = '2s'"); err != nil {
			return err
		}
		if _, err := stock.LockOrdered(context.Background(), tx, order); err != nil {
			return err
		}
		lines := make([]stock.Line, len(order))
		for j, id := range order {
			lines[j] = stock.Line{ProductID: id, Quantity: 1}
		}
		return stock.Reserve(context.Background(), tx, lines)
	})
}

// Review T1 temuan 3: bukti deterministik kunci berurutan. Tx A memegang produk dengan id terkecil; Tx B memanggil
// LockOrdered([terbesar, terkecil]) dan harus tertahan di produk terkecil TANPA sudah mengunci yang terbesar.
func TestLockOrderedLocksInProductIDOrder(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	x, y := product(t, pool, "X", 10, 0), product(t, pool, "Y", 10, 0)
	var lo, hi string
	if err := pool.QueryRow(ctx, "SELECT min(product_id::text), max(product_id::text) FROM stock WHERE product_id IN ($1, $2)", x, y).Scan(&lo, &hi); err != nil {
		t.Fatal(err)
	}
	// UPDATE menulis versi baru baris id terkecil di belakang heap: tanpa ORDER BY, scan fisik selalu bertemu id
	// terbesar lebih dulu, sehingga test ini pasti merah bila pengurutan hilang (bukan tergantung uuid acak).
	if _, err := pool.Exec(ctx, "UPDATE stock SET updated_at = now() WHERE product_id = $1", lo); err != nil {
		t.Fatal(err)
	}
	txA, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = txA.Rollback(ctx) }()
	if _, err := txA.Exec(ctx, "SELECT 1 FROM stock WHERE product_id = $1 FOR UPDATE", lo); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- inTx(t, pool, func(tx pgx.Tx) error {
			// Paksa scan heap: urutan kunci tidak boleh bergantung pada rencana query (index scan PK kebetulan urut).
			if _, err := tx.Exec(ctx, "SET LOCAL enable_indexscan = off; SET LOCAL enable_bitmapscan = off"); err != nil {
				return err
			}
			_, err := stock.LockOrdered(ctx, tx, []string{hi, lo})
			return err
		})
	}()
	// Tunggu sampai Tx B benar-benar menunggu kunci (terlihat di pg_stat_activity).
	waitForLockWaiter(t, pool)
	txC, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, nowaitErr := txC.Exec(ctx, "SELECT 1 FROM stock WHERE product_id = $1 FOR UPDATE NOWAIT", hi)
	_ = txC.Rollback(ctx)
	if nowaitErr != nil {
		t.Fatal("produk dengan id terbesar sudah dikunci sebelum id terkecil: LockOrdered tidak mengunci berurutan")
	}
	_ = txA.Rollback(ctx)
	if err := <-done; err != nil {
		t.Fatalf("LockOrdered setelah kunci dilepas: %v", err)
	}
}

func waitForLockWaiter(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var n int
		_ = pool.QueryRow(context.Background(), "SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND query LIKE '%FROM stock s%'").Scan(&n)
		if n > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("transaksi B tidak pernah menunggu kunci")
}

// Review T1 saran 4: operasi yang tidak mengenai semua baris (produk tanpa stok, id ganda) harus gagal.
func TestOperationsFailWhenRowsMissingOrDuplicated(t *testing.T) {
	pool := dbtest.New(t)
	a := product(t, pool, "A", 10, 5)
	missing := "0b9a4f3e-8a2c-4d1e-9f00-1234567890ab"
	cases := map[string][]stock.Line{
		"produk tanpa baris stok": {{ProductID: a, Quantity: 1}, {ProductID: missing, Quantity: 1}},
		"id ganda":                {{ProductID: a, Quantity: 1}, {ProductID: a, Quantity: 1}},
	}
	for name, lines := range cases {
		for op, fn := range map[string]func(context.Context, pgx.Tx, []stock.Line) error{"reserve": stock.Reserve, "release": stock.Release, "sell": stock.Sell} {
			err := inTx(t, pool, func(tx pgx.Tx) error {
				if _, err := stock.LockOrdered(context.Background(), tx, []string{a, missing}); err != nil {
					return err
				}
				return fn(context.Background(), tx, lines)
			})
			if err == nil {
				t.Errorf("%s / %s: error = nil", name, op)
			}
		}
	}
	if l := level(t, pool, a); l != (stock.Level{OnHand: 10, Reserved: 5}) {
		t.Fatalf("stok berubah: %+v", l)
	}
}
