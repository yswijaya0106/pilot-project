package catalog

import (
	"context"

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

// ListActive mengembalikan maksimal limit produk aktif setelah cursor, terbaru dulu.
func (r *Repository) ListActive(ctx context.Context, after *Cursor, limit int) ([]Product, error) {
	return nil, nil
}

// GetActive mengembalikan satu produk aktif.
func (r *Repository) GetActive(ctx context.Context, id string) (Product, error) {
	return Product{}, nil
}
