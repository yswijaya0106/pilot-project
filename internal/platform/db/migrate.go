package db

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// MigrationLockID adalah kunci advisory agar beberapa instance yang start bersamaan tidak menjalankan migrasi ganda.
const MigrationLockID = 2026120401

// MigrationLockWait membatasi lama menunggu instance lain menyelesaikan migrasi. statement_timeout biasa (1 s) terlalu
// pendek: instance yang start bersamaan gagal bila migrasi instance lain berjalan > 1 s (CI PR #35).
const MigrationLockWait = 2 * time.Minute

// Migrate menjalankan file *.sql di fsys yang belum tercatat di schema_migrations, berurutan, satu transaksi per file.
func Migrate(ctx context.Context, pool *pgxpool.Pool, fsys fs.FS) error {
	names, err := fs.Glob(fsys, "*.sql")
	if err != nil {
		return fmt.Errorf("daftar migrasi: %w", err)
	}
	sort.Strings(names)

	conn, err := pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("acquire koneksi migrasi: %w", err)
	}
	defer conn.Release()

	if err := lockMigrations(ctx, conn); err != nil {
		return fmt.Errorf("kunci migrasi: %w", err)
	}
	defer func() { _, _ = conn.Exec(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock($1)", MigrationLockID) }()

	if _, err := conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		return fmt.Errorf("tabel schema_migrations: %w", err)
	}
	for _, name := range names {
		if err := applyOne(ctx, conn.Conn(), fsys, name); err != nil {
			return err
		}
	}
	return nil
}

// lockMigrations menunggu kunci advisory hingga MigrationLockWait. statement_timeout dinaikkan hanya selama menunggu
// (SET sesi, karena kunci diambil di luar transaksi), lalu RESET ke nilai startup koneksi. Bila RESET gagal, koneksi
// ditutup agar tidak kembali ke pool dengan timeout yang salah; menutup koneksi juga melepas kunci.
func lockMigrations(ctx context.Context, conn *pgxpool.Conn) error {
	if _, err := conn.Exec(ctx, "SET statement_timeout = "+strconv.FormatInt(MigrationLockWait.Milliseconds(), 10)); err != nil {
		return fmt.Errorf("naikkan statement_timeout: %w", err)
	}
	_, lockErr := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", MigrationLockID)
	// Batas sendiri untuk RESET: ctx bisa sudah dibatalkan, dan statement_timeout sesi masih 2 menit.
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if _, err := conn.Exec(rctx, "RESET statement_timeout"); err != nil {
		_ = conn.Conn().Close(rctx) // pgxpool menghancurkan koneksi tertutup saat Release
		return errors.Join(lockErr, fmt.Errorf("kembalikan statement_timeout: %w", err))
	}
	return lockErr
}

func applyOne(ctx context.Context, conn *pgx.Conn, fsys fs.FS, name string) error {
	var done bool
	if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = $1)", name).Scan(&done); err != nil {
		return fmt.Errorf("cek migrasi %s: %w", name, err)
	}
	if done {
		return nil
	}
	body, err := fs.ReadFile(fsys, name)
	if err != nil {
		return fmt.Errorf("baca migrasi %s: %w", name, err)
	}
	if strings.TrimSpace(string(body)) == "" {
		return fmt.Errorf("migrasi %s kosong", name)
	}
	tx, err := conn.Begin(ctx)
	if err != nil {
		return fmt.Errorf("mulai transaksi %s: %w", name, err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if _, err := tx.Exec(ctx, string(body)); err != nil {
		return fmt.Errorf("jalankan migrasi %s: %w", name, err)
	}
	if _, err := tx.Exec(ctx, "INSERT INTO schema_migrations (version) VALUES ($1)", name); err != nil {
		return fmt.Errorf("catat migrasi %s: %w", name, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit migrasi %s: %w", name, err)
	}
	return nil
}
