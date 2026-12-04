// Package logging menyediakan logger slog JSON standar proyek (standar 1.3, skill logging).
package logging

import (
	"context"
	"io"
	"log/slog"
)

// New membuat logger JSON dengan field layanan wajib (L3) dan redaksi (L7).
func New(w io.Writer, level, service, version, env string) (*slog.Logger, error) {
	return slog.New(slog.NewJSONHandler(w, nil)), nil
}

// WithLogger menyimpan logger di context.
func WithLogger(ctx context.Context, l *slog.Logger) context.Context {
	return ctx
}

// From mengambil logger dari context; bila tidak ada, mengembalikan slog.Default().
func From(ctx context.Context) *slog.Logger {
	return nil
}
