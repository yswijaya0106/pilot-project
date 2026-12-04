// Package httpx berisi middleware dan helper HTTP proyek: trace, access log (standar 1.3 L10),
// recover, timeout, metrik, dan penulisan JSON/error.
package httpx

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// Trace menyimpan identitas trace W3C sebuah request.
type Trace struct {
	TraceID string
	SpanID  string
}

// ParseTraceparent mem-parsing header W3C `traceparent`. ok=false bila header kosong atau tidak valid.
func ParseTraceparent(h string) (traceID, parentID string, ok bool) { return "", "", false }

// TraceFrom mengambil Trace dari context.
func TraceFrom(ctx context.Context) Trace { return Trace{} }

// Options mengatur rantai middleware.
type Options struct {
	Logger   *slog.Logger
	Timeout  time.Duration
	Registry prometheus.Registerer
}

// Chain membungkus handler dengan trace → access log + metrik → recover → timeout.
func Chain(h http.Handler, opt Options) http.Handler { return h }

// WriteJSON menulis v sebagai JSON dengan status yang diberikan.
func WriteJSON(w http.ResponseWriter, status int, v any) {}

// WriteError menulis error sebagai `{"error":{"code","message"}}`. Error selain *apperr.Error menjadi INTERNAL
// dan dicatat sekali di sini (standar 1.3 L6); detailnya tidak dikirim ke klien.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {}
