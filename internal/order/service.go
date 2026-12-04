package order

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/yswijaya0106/pilot-project/internal/cart"
)

// Authorizer memeriksa token keranjang (diimplementasikan cart.Repository).
type Authorizer interface {
	Authorize(ctx context.Context, id, token string) error
}

// Result adalah hasil checkout: body JSON yang dikirim ke klien (disimpan untuk replay idempotency).
type Result struct {
	Order    Order
	Body     []byte
	Replayed bool
}

// Service menjalankan checkout dalam satu transaksi (plan 002 LLD, ADR 0002).
type Service struct {
	pool *pgxpool.Pool
	auth Authorizer
}

// NewService membuat Service.
func NewService(pool *pgxpool.Pool, auth Authorizer) *Service {
	return &Service{pool: pool, auth: auth}
}

// cartLine adalah item keranjang beserta data produk saat checkout (sumber snapshot).
type cartLine struct {
	item   Item
	active bool
}

// Checkout memesan stok dan membuat order secara atomik dan idempoten.
//
// Urutan dalam satu transaksi: klaim idempotency key → kunci keranjang → kunci baris stok berurutan menurut
// product_id (ADR 0002, mencegah deadlock) → periksa stok → pesan stok → buat order + snapshot + riwayat →
// tandai keranjang CHECKED_OUT → simpan respons. Kegagalan apa pun membatalkan semuanya, termasuk klaim key.
func (s *Service) Checkout(ctx context.Context, cartID, token, key string, in CheckoutInput) (Result, error) {
	if err := s.auth.Authorize(ctx, cartID, token); err != nil {
		if errors.Is(err, cart.ErrNotFound) {
			return Result{}, ErrCartNotFound
		}
		return Result{}, err
	}
	var res Result
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// lock_timeout < statement_timeout (db.StatementTimeoutMS) agar menunggu kunci menghasilkan 55P03 → 503.
		if _, err := tx.Exec(ctx, "SET LOCAL lock_timeout = '500ms'"); err != nil {
			return fmt.Errorf("lock_timeout: %w", err)
		}
		replay, err := claimKey(ctx, tx, cartID, key, RequestHash(in))
		if err != nil || replay != nil {
			if replay != nil {
				res = *replay
			}
			return err
		}
		res, err = placeOrder(ctx, tx, cartID, key, in)
		return err
	})
	if err != nil {
		return Result{}, mapDBError(err)
	}
	return res, nil
}

// claimKey mencatat key sebagai IN_PROGRESS. Bila key sudah ada: replay respons tersimpan (isi sama),
// ErrKeyReused (isi beda), atau ErrInProgress. Permintaan bersamaan dengan key sama menunggu di unique index
// sampai transaksi pertama selesai, lalu membaca hasilnya (AC-002-10).
func claimKey(ctx context.Context, tx pgx.Tx, cartID, key string, hash []byte) (*Result, error) {
	tag, err := tx.Exec(ctx, `INSERT INTO idempotency_keys (cart_id, key, request_hash, status)
		VALUES ($1::uuid, $2, $3, 'IN_PROGRESS') ON CONFLICT DO NOTHING`, cartID, key, hash)
	if err != nil {
		return nil, fmt.Errorf("klaim idempotency key: %w", err)
	}
	if tag.RowsAffected() == 1 {
		return nil, nil
	}
	var (
		status string
		stored []byte
		body   []byte
	)
	err = tx.QueryRow(ctx, `SELECT status, request_hash, response_body FROM idempotency_keys
		WHERE cart_id = $1::uuid AND key = $2`, cartID, key).Scan(&status, &stored, &body)
	if err != nil {
		return nil, fmt.Errorf("baca idempotency key: %w", err)
	}
	switch {
	case status != "COMPLETED":
		return nil, ErrInProgress
	case !bytes.Equal(stored, hash):
		return nil, ErrKeyReused
	}
	return &Result{Body: body, Replayed: true}, nil
}

func placeOrder(ctx context.Context, tx pgx.Tx, cartID, key string, in CheckoutInput) (Result, error) {
	// FOR NO KEY UPDATE (bukan FOR UPDATE): kompatibel dengan FOR KEY SHARE yang diambil pemeriksaan FK saat
	// transaksi lain meng-INSERT idempotency_keys untuk keranjang yang sama. FOR UPDATE di sini menyebabkan
	// deadlock pada dua checkout bersamaan dengan key berbeda (review keamanan T3, temuan 1).
	var status string
	if err := tx.QueryRow(ctx, "SELECT status FROM carts WHERE id = $1::uuid FOR NO KEY UPDATE", cartID).Scan(&status); err != nil {
		return Result{}, fmt.Errorf("kunci keranjang: %w", err)
	}
	if status != cart.StatusOpen {
		return Result{}, ErrCheckedOut
	}
	lines, err := loadLines(ctx, tx, cartID)
	if err != nil {
		return Result{}, err
	}
	if err := reserveStock(ctx, tx, lines); err != nil {
		return Result{}, err
	}
	o, err := insertOrder(ctx, tx, cartID, lines, in)
	if err != nil {
		return Result{}, err
	}
	body, err := SummaryJSON(o)
	if err != nil {
		return Result{}, err
	}
	if _, err := tx.Exec(ctx, "UPDATE carts SET status = 'CHECKED_OUT', updated_at = now() WHERE id = $1::uuid", cartID); err != nil {
		return Result{}, fmt.Errorf("tandai keranjang: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE idempotency_keys SET status = 'COMPLETED', response_status = 201, response_body = $3
		WHERE cart_id = $1::uuid AND key = $2`, cartID, key, body); err != nil {
		return Result{}, fmt.Errorf("simpan respons idempotency: %w", err)
	}
	return Result{Order: o, Body: body}, nil
}

func loadLines(ctx context.Context, tx pgx.Tx, cartID string) ([]cartLine, error) {
	rows, err := tx.Query(ctx, `
		SELECT ci.product_id::text, p.sku, p.name, ci.quantity, p.price_amount, p.active
		FROM cart_items ci JOIN products p ON p.id = ci.product_id
		WHERE ci.cart_id = $1::uuid
		ORDER BY ci.product_id`, cartID)
	if err != nil {
		return nil, fmt.Errorf("baca isi keranjang: %w", err)
	}
	lines, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (cartLine, error) {
		var l cartLine
		err := row.Scan(&l.item.ProductID, &l.item.SKU, &l.item.Name, &l.item.Quantity, &l.item.UnitPrice, &l.active)
		return l, err
	})
	if err != nil {
		return nil, fmt.Errorf("baca isi keranjang: %w", err)
	}
	if len(lines) == 0 {
		return nil, ErrEmptyCart
	}
	return lines, nil
}

// reserveStock mengunci baris stok berurutan menurut product_id (ADR 0002), memeriksa ketersediaan,
// lalu memesan semua item dalam satu UPDATE. Produk nonaktif dianggap stok 0.
func reserveStock(ctx context.Context, tx pgx.Tx, lines []cartLine) error {
	pids := make([]string, len(lines))
	qtys := make([]int32, len(lines))
	for i, l := range lines {
		pids[i], qtys[i] = l.item.ProductID, int32(l.item.Quantity)
	}
	rows, err := tx.Query(ctx, `SELECT product_id::text, on_hand - reserved FROM stock
		WHERE product_id = ANY($1::uuid[]) ORDER BY product_id FOR UPDATE`, pids)
	if err != nil {
		return fmt.Errorf("kunci stok: %w", err)
	}
	available := map[string]int{}
	var pid string
	var n int
	if _, err := pgx.ForEachRow(rows, []any{&pid, &n}, func() error { available[pid] = n; return nil }); err != nil {
		return fmt.Errorf("kunci stok: %w", err)
	}
	var short []Shortage
	for _, l := range lines {
		avail := max(available[l.item.ProductID], 0)
		if !l.active {
			avail = 0
		}
		if avail < l.item.Quantity {
			short = append(short, Shortage{ProductID: l.item.ProductID, Requested: l.item.Quantity, Available: avail})
		}
	}
	if len(short) > 0 {
		return &OutOfStockError{Shortages: short}
	}
	_, err = tx.Exec(ctx, `UPDATE stock s SET reserved = s.reserved + v.qty, updated_at = now()
		FROM unnest($1::uuid[], $2::int[]) AS v(pid, qty) WHERE s.product_id = v.pid`, pids, qtys)
	if err != nil {
		return fmt.Errorf("pesan stok: %w", err)
	}
	return nil
}

func insertOrder(ctx context.Context, tx pgx.Tx, cartID string, lines []cartLine, in CheckoutInput) (Order, error) {
	o := Order{CartID: cartID, Items: make([]Item, len(lines))}
	var (
		pids, skus, names []string
		prices            []int64
		qtys              []int32
	)
	for i, l := range lines {
		o.Items[i] = l.item
		o.Total += l.item.UnitPrice * int64(l.item.Quantity)
		pids, skus, names = append(pids, l.item.ProductID), append(skus, l.item.SKU), append(names, l.item.Name)
		prices, qtys = append(prices, l.item.UnitPrice), append(qtys, int32(l.item.Quantity))
	}
	err := tx.QueryRow(ctx, `
		INSERT INTO orders (cart_id, total_amount, customer_name, customer_email, customer_phone, shipping_address, expires_at)
		VALUES ($1::uuid, $2, $3, $4, $5, $6, now() + make_interval(secs => $7))
		RETURNING id::text, status, expires_at, created_at`,
		cartID, o.Total, strings.TrimSpace(in.Customer.Name), in.Customer.Email, in.Customer.Phone,
		strings.TrimSpace(in.ShippingAddress), PaymentWindow.Seconds(),
	).Scan(&o.ID, &o.Status, &o.ExpiresAt, &o.CreatedAt)
	if err != nil {
		return Order{}, fmt.Errorf("buat order: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO order_items (order_id, product_id, sku, name, unit_price, quantity)
		SELECT $1::uuid, v.pid, v.sku, v.name, v.price, v.qty
		FROM unnest($2::uuid[], $3::text[], $4::text[], $5::bigint[], $6::int[]) AS v(pid, sku, name, price, qty)`,
		o.ID, pids, skus, names, prices, qtys); err != nil {
		return Order{}, fmt.Errorf("snapshot item order: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO order_status_history (order_id, from_status, to_status, reason)
		VALUES ($1::uuid, NULL, $2, 'checkout')`, o.ID, o.Status); err != nil {
		return Order{}, fmt.Errorf("riwayat status: %w", err)
	}
	return o, nil
}

// mapDBError mengubah lock_timeout (55P03), deadlock (40P01), dan statement_timeout (57014) menjadi
// ErrLockTimeout (503, aman diulang dengan key yang sama).
func mapDBError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && (pgErr.Code == "55P03" || pgErr.Code == "40P01" || pgErr.Code == "57014") {
		return ErrLockTimeout
	}
	return err
}
