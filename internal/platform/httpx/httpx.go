// Package httpx berisi middleware dan helper HTTP proyek: trace, access log (standar 1.3 L10),
// recover, timeout, metrik, dan penulisan JSON/error.
package httpx

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// Options mengatur rantai middleware.
type Options struct {
	Logger   *slog.Logger
	Timeout  time.Duration
	Registry prometheus.Registerer
}

// Chain membungkus handler dengan trace → access log + metrik → recover → timeout.
// Urutan ini membuat access log mencatat status 500 dari panic dan semua log membawa trace_id.
func Chain(h http.Handler, opt Options) http.Handler {
	h = captureRoute(h)
	h = withTimeout(h, opt.Timeout)
	h = withRecover(h)
	h = withAccessLog(h, newMetrics(opt.Registry))
	return withTrace(h, opt.Logger)
}
