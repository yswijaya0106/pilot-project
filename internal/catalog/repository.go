package catalog

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// DB adalah bagian pool yang dipakai repository; memudahkan penghitungan query di test (TC-001-12).
type DB interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// Repository membaca katalog dari PostgreSQL dengan satu query per operasi.
type Repository struct{ db DB }

// NewRepository membuat Repository.
func NewRepository(db DB) *Repository { return &Repository{db: db} }

const productColumns = `p.id::text, p.sku, p.name, p.description, p.price_amount, p.currency, p.created_at, s.on_hand, s.reserved`

// Halaman pertama dan halaman berikutnya memakai query terpisah agar index parsial
// products_active_created_idx dipakai di keduanya (tanpa OR yang menyulitkan planner).
const (
	listFirstSQL = `SELECT ` + productColumns + `
		FROM products p JOIN stock s ON s.product_id = p.id
		WHERE p.active
		ORDER BY p.created_at DESC, p.id DESC
		LIMIT $1`
	listAfterSQL = `SELECT ` + productColumns + `
		FROM products p JOIN stock s ON s.product_id = p.id
		WHERE p.active AND (p.created_at, p.id) < ($1, $2::uuid)
		ORDER BY p.created_at DESC, p.id DESC
		LIMIT $3`
	getSQL = `SELECT ` + productColumns + `
		FROM products p JOIN stock s ON s.product_id = p.id
		WHERE p.id = $1::uuid AND p.active`
)

// ListActive mengembalikan maksimal limit+1 produk aktif setelah cursor, terbaru dulu (lihat Store).
func (r *Repository) ListActive(ctx context.Context, after *Cursor, limit int) ([]Product, error) {
	var (
		rows pgx.Rows
		err  error
	)
	if after == nil {
		rows, err = r.db.Query(ctx, listFirstSQL, limit+1)
	} else {
		rows, err = r.db.Query(ctx, listAfterSQL, after.CreatedAt, after.ID, limit+1)
	}
	if err != nil {
		return nil, fmt.Errorf("list produk: %w", err)
	}
	products, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Product, error) { return scanProduct(row) })
	if err != nil {
		return nil, fmt.Errorf("baca produk: %w", err)
	}
	return products, nil
}

// GetActive mengembalikan satu produk aktif.
func (r *Repository) GetActive(ctx context.Context, id string) (Product, error) {
	p, err := scanProduct(r.db.QueryRow(ctx, getSQL, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Product{}, ErrNotFound
	}
	if err != nil {
		return Product{}, fmt.Errorf("ambil produk: %w", err)
	}
	return p, nil
}

func scanProduct(row pgx.Row) (Product, error) {
	var (
		p                Product
		onHand, reserved int
	)
	err := row.Scan(&p.ID, &p.SKU, &p.Name, &p.Description, &p.PriceAmount, &p.Currency, &p.CreatedAt, &onHand, &reserved)
	p.Available = AvailableStock(onHand, reserved)
	return p, err
}
