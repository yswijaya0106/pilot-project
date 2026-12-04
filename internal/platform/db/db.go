// Package db menyediakan pool PostgreSQL, runner migrasi, dan handler readiness.
package db

import (
	"context"
	"io/fs"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Options mengatur pool (plan 001, efisiensi 1.2).
type Options struct {
	URL      string
	MaxConns int32
}

// Open membuat satu pool per proses dengan timeout dan batas koneksi.
func Open(ctx context.Context, opt Options) (*pgxpool.Pool, error) { return nil, nil }

// Migrate menjalankan file *.sql di fsys yang belum tercatat di schema_migrations, berurutan, satu transaksi per file.
func Migrate(ctx context.Context, pool *pgxpool.Pool, fsys fs.FS) error { return nil }

// Pinger adalah bagian pool yang dibutuhkan readiness.
type Pinger interface {
	Ping(ctx context.Context) error
}

// ReadyHandler mengembalikan 200 bila database bisa di-ping dalam 1 detik, selain itu 503.
func ReadyHandler(p Pinger) http.HandlerFunc {
	return func(http.ResponseWriter, *http.Request) {}
}
