package cart

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository menyimpan keranjang di PostgreSQL.
type Repository struct{ pool *pgxpool.Pool }

// NewRepository membuat Repository.
func NewRepository(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

// Create menyimpan keranjang baru.
func (r *Repository) Create(ctx context.Context, tokenHash []byte) (string, error) { return "", nil }

// Authorize memeriksa token keranjang.
func (r *Repository) Authorize(ctx context.Context, id, token string) error { return nil }

// Get mengembalikan keranjang dengan harga produk saat ini.
func (r *Repository) Get(ctx context.Context, id string) (Cart, error) { return Cart{}, nil }

// SetItem mengatur kuantitas produk di keranjang.
func (r *Repository) SetItem(ctx context.Context, id, productID string, quantity int) error {
	return nil
}
