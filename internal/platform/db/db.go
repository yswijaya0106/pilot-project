// Package db menyediakan pool PostgreSQL, runner migrasi, dan handler readiness.
package db

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/yswijaya0106/pilot-project/internal/platform/apperr"
	"github.com/yswijaya0106/pilot-project/internal/platform/httpx"
)

// Options mengatur pool (plan 001, efisiensi 1.2).
type Options struct {
	URL      string
	MaxConns int32
}

const (
	maxConnsLimit   = 50
	minConns        = 2
	connectTimeout  = 2 * time.Second
	statementTimout = "1000" // milidetik; query lambat dihentikan server (plan 001)
	readyTimeout    = time.Second
)

// Open membuat satu pool per proses dengan timeout dan batas koneksi. Pool belum tentu sudah terhubung;
// readiness (/readyz) yang memastikannya.
func Open(ctx context.Context, opt Options) (*pgxpool.Pool, error) {
	if opt.URL == "" {
		return nil, errors.New("DATABASE_URL kosong")
	}
	if opt.MaxConns < 1 || opt.MaxConns > maxConnsLimit {
		return nil, fmt.Errorf("MaxConns %d di luar rentang 1..%d", opt.MaxConns, maxConnsLimit)
	}
	cfg, err := pgxpool.ParseConfig(opt.URL)
	if err != nil {
		return nil, fmt.Errorf("parse DATABASE_URL: %w", err)
	}
	cfg.MaxConns = opt.MaxConns
	cfg.MinConns = min(minConns, opt.MaxConns)
	cfg.MaxConnLifetime = 30 * time.Minute
	cfg.MaxConnIdleTime = 5 * time.Minute
	cfg.HealthCheckPeriod = 30 * time.Second
	cfg.ConnConfig.ConnectTimeout = connectTimeout
	cfg.ConnConfig.RuntimeParams["statement_timeout"] = statementTimout
	cfg.ConnConfig.RuntimeParams["application_name"] = "pilot-order"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("buat pool: %w", err)
	}
	return pool, nil
}

// Pinger adalah bagian pool yang dibutuhkan readiness.
type Pinger interface {
	Ping(ctx context.Context) error
}

// ReadyHandler mengembalikan 200 bila database bisa di-ping dalam 1 detik, selain itu 503.
// Kegagalan tidak dicatat terpisah: access log sudah mencatat status 503 (standar 1.3 L8).
func ReadyHandler(p Pinger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), readyTimeout)
		defer cancel()
		if err := p.Ping(ctx); err != nil {
			httpx.WriteError(w, r, apperr.New(apperr.Unavailable, "database tidak bisa dihubungi"))
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ready"})
	}
}
