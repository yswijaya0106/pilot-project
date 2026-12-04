package cart

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository menyimpan keranjang di PostgreSQL.
type Repository struct{ pool *pgxpool.Pool }

// NewRepository membuat Repository.
func NewRepository(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

// dummyHash dipakai saat keranjang tidak ada agar waktu respons mirip dengan token salah.
var dummyHash = HashToken("keranjang-tidak-ada")

// Create menyimpan keranjang baru.
func (r *Repository) Create(ctx context.Context, tokenHash []byte) (string, error) {
	var id string
	if err := r.pool.QueryRow(ctx, "INSERT INTO carts (token_hash) VALUES ($1) RETURNING id::text", tokenHash).Scan(&id); err != nil {
		return "", fmt.Errorf("buat keranjang: %w", err)
	}
	return id, nil
}

// Authorize memeriksa token keranjang; keranjang tidak ada dan token salah sama-sama ErrNotFound.
func (r *Repository) Authorize(ctx context.Context, id, token string) error {
	var stored []byte
	err := r.pool.QueryRow(ctx, "SELECT token_hash FROM carts WHERE id = $1::uuid", id).Scan(&stored)
	if errors.Is(err, pgx.ErrNoRows) {
		TokenMatches(dummyHash, token)
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("baca keranjang: %w", err)
	}
	if !TokenMatches(stored, token) {
		return ErrNotFound
	}
	return nil
}

// Get mengembalikan keranjang dengan harga produk saat ini dalam satu query.
func (r *Repository) Get(ctx context.Context, id string) (Cart, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT c.status, ci.product_id::text, p.sku, p.name, ci.quantity, p.price_amount
		FROM carts c
		LEFT JOIN cart_items ci ON ci.cart_id = c.id
		LEFT JOIN products p ON p.id = ci.product_id
		WHERE c.id = $1::uuid
		ORDER BY p.sku`, id)
	if err != nil {
		return Cart{}, fmt.Errorf("baca keranjang: %w", err)
	}
	defer rows.Close()
	c := Cart{ID: id, Items: []Item{}}
	found := false
	for rows.Next() {
		found = true
		var (
			pid, sku, name *string
			qty            *int
			price          *int64
		)
		if err := rows.Scan(&c.Status, &pid, &sku, &name, &qty, &price); err != nil {
			return Cart{}, fmt.Errorf("baca item keranjang: %w", err)
		}
		if pid != nil {
			c.Items = append(c.Items, Item{ProductID: *pid, SKU: *sku, Name: *name, Quantity: *qty, UnitPrice: *price})
		}
	}
	if err := rows.Err(); err != nil {
		return Cart{}, fmt.Errorf("baca item keranjang: %w", err)
	}
	if !found {
		return Cart{}, ErrNotFound
	}
	return c, nil
}

// SetItem mengatur kuantitas produk di keranjang dalam satu transaksi yang mengunci baris keranjang,
// sehingga batas 20 produk dan status OPEN tetap benar walau ada permintaan bersamaan.
func (r *Repository) SetItem(ctx context.Context, id, productID string, quantity int) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		var status string
		if err := tx.QueryRow(ctx, "SELECT status FROM carts WHERE id = $1::uuid FOR UPDATE", id).Scan(&status); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("kunci keranjang: %w", err)
		}
		if status != StatusOpen {
			return ErrCheckedOut
		}
		if quantity == 0 {
			_, err := tx.Exec(ctx, "DELETE FROM cart_items WHERE cart_id = $1::uuid AND product_id = $2::uuid", id, productID)
			return wrap(err, "hapus item")
		}
		return upsertItem(ctx, tx, id, productID, quantity)
	})
}

func upsertItem(ctx context.Context, tx pgx.Tx, id, productID string, quantity int) error {
	var active, inCart bool
	var count int
	err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM products WHERE id = $2::uuid AND active),
		       EXISTS (SELECT 1 FROM cart_items WHERE cart_id = $1::uuid AND product_id = $2::uuid),
		       (SELECT count(*) FROM cart_items WHERE cart_id = $1::uuid)`, id, productID).Scan(&active, &inCart, &count)
	if err != nil {
		return fmt.Errorf("cek item: %w", err)
	}
	if !active {
		return ErrProductNotFound
	}
	if !inCart && count >= MaxItems {
		return ErrLimitExceeded
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO cart_items (cart_id, product_id, quantity) VALUES ($1::uuid, $2::uuid, $3)
		ON CONFLICT (cart_id, product_id) DO UPDATE SET quantity = EXCLUDED.quantity`, id, productID, quantity)
	if err != nil {
		return fmt.Errorf("simpan item: %w", err)
	}
	_, err = tx.Exec(ctx, "UPDATE carts SET updated_at = now() WHERE id = $1::uuid", id)
	return wrap(err, "perbarui keranjang")
}

func wrap(err error, op string) error {
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}
