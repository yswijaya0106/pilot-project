// Command api menjalankan layanan HTTP pilot-order.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/yswijaya0106/pilot-project/internal/cart"
	"github.com/yswijaya0106/pilot-project/internal/catalog"
	"github.com/yswijaya0106/pilot-project/internal/order"
	"github.com/yswijaya0106/pilot-project/internal/payment"
	"github.com/yswijaya0106/pilot-project/internal/platform/config"
	"github.com/yswijaya0106/pilot-project/internal/platform/db"
	"github.com/yswijaya0106/pilot-project/internal/platform/httpx"
	"github.com/yswijaya0106/pilot-project/internal/platform/logging"
	"github.com/yswijaya0106/pilot-project/migrations"
)

// requestTimeout membatasi setiap request (plan 001: timeout 2 s).
const requestTimeout = 2 * time.Second

// version diisi lewat -ldflags saat build.
var version = "dev"

func newRouter() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"status":"ok"}`)
	})
	return mux
}

// newHandler memasang route dan rangkaian middleware (trace, access log, metrik, recover, timeout).
func newHandler(log *slog.Logger, pool *pgxpool.Pool, webhookSecret string) http.Handler {
	reg := prometheus.NewRegistry()
	reg.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	mux := newRouter()
	mux.Handle("GET /readyz", db.ReadyHandler(pool))
	catalog.NewHandler(catalog.NewRepository(pool)).Register(mux)
	carts := cart.NewRepository(pool)
	cart.NewHandler(carts).Register(mux)
	order.NewHandler(order.NewService(pool, carts), reg).Register(mux)
	payment.NewHandler(payment.NewService(pool), payment.NewVerifier(webhookSecret, time.Now), reg).Register(mux)
	mux.Handle("GET /metrics", promhttp.HandlerFor(reg, promhttp.HandlerOpts{}))
	return httpx.Chain(mux, httpx.Options{Logger: log, Timeout: requestTimeout, Registry: reg})
}

// run menjalankan server sampai ctx dibatalkan. ready (boleh nil) menerima alamat yang didengarkan.
func run(ctx context.Context, getenv func(string) string, stdout io.Writer, ready chan<- string) error {
	cfg, err := config.Load(getenv)
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	log, err := logging.New(stdout, cfg.LogLevel, cfg.Name, version, cfg.Env)
	if err != nil {
		return fmt.Errorf("logger: %w", err)
	}

	pool, err := openDatabase(ctx, cfg)
	if err != nil {
		return err
	}
	defer pool.Close()

	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", cfg.HTTPAddr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", cfg.HTTPAddr, err)
	}
	srv := &http.Server{
		Handler:           newHandler(log, pool, cfg.WebhookSecret),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return logging.WithLogger(ctx, log) },
	}

	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	log.InfoContext(ctx, "server started", "addr", ln.Addr().String())
	if ready != nil {
		ready <- ln.Addr().String()
	}

	select {
	case err := <-errc:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.ShutdownTimeout)
	defer cancel()
	if err := shutdown(shutdownCtx, srv, errc); err != nil {
		return err
	}
	log.InfoContext(shutdownCtx, "server stopped")
	return nil
}

// openDatabase membuat pool dan menjalankan migrasi yang belum diterapkan.
func openDatabase(ctx context.Context, cfg config.Config) (*pgxpool.Pool, error) {
	pool, err := db.Open(ctx, db.Options{URL: cfg.DatabaseURL, MaxConns: cfg.DBMaxConns})
	if err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	if err := db.Migrate(ctx, pool, migrations.FS); err != nil {
		pool.Close()
		return nil, fmt.Errorf("migrasi: %w", err)
	}
	return pool, nil
}

// shutdown berhenti menerima koneksi baru dan menunggu request berjalan selesai dalam batas waktu ctx.
func shutdown(ctx context.Context, srv *http.Server, errc <-chan error) error {
	if err := srv.Shutdown(ctx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	if err := <-errc; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve: %w", err)
	}
	return nil
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Getenv, os.Stdout, nil); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
