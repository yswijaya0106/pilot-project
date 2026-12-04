// Package dbtest menyediakan database uji terisolasi: satu schema per test, sudah dimigrasi, dihapus setelah test.
package dbtest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/yswijaya0106/pilot-project/internal/platform/db"
	"github.com/yswijaya0106/pilot-project/migrations"
)

// URL mengembalikan URL database uji dari TEST_DATABASE_URL atau DATABASE_URL.
// Tanpa URL: test di-skip secara lokal, tetapi GAGAL di CI (CI=true) agar tidak pernah lolos diam-diam (standar 7.2).
func URL(t testing.TB) string {
	t.Helper()
	for _, k := range []string{"TEST_DATABASE_URL", "DATABASE_URL"} {
		if v := os.Getenv(k); v != "" {
			return v
		}
	}
	if os.Getenv("CI") == "true" {
		t.Fatal("DATABASE_URL tidak diset di CI; test database tidak boleh dilewati")
	}
	t.Skip("DATABASE_URL tidak diset; jalankan PostgreSQL lokal untuk test ini")
	return ""
}

// New membuat pool ke schema baru yang sudah dimigrasi. Schema dihapus saat test selesai.
func New(t testing.TB) *pgxpool.Pool {
	t.Helper()
	pool := NewSchema(t)
	if err := db.Migrate(context.Background(), pool, migrations.FS); err != nil {
		t.Fatalf("migrasi: %v", err)
	}
	return pool
}

// NewSchema membuat pool ke schema baru yang kosong (belum dimigrasi).
func NewSchema(t testing.TB) *pgxpool.Pool {
	t.Helper()
	ctx := context.Background()
	base := URL(t)

	admin, err := pgxpool.New(ctx, base)
	if err != nil {
		t.Fatalf("koneksi admin: %v", err)
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	schema := "t_" + hex.EncodeToString(b)
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		admin.Close()
		t.Fatalf("buat schema: %v", err)
	}

	cfg, err := pgxpool.ParseConfig(base)
	if err != nil {
		t.Fatalf("parse URL: %v", err)
	}
	db.ApplyRuntimeParams(cfg) // statement_timeout sama dengan produksi
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	cfg.MaxConns = 10 // sama dengan pool produksi agar uji konkurensi (TC-002-16) realistis
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("pool uji: %v", err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
		admin.Close()
	})
	return pool
}
