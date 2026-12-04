// Package logging menyediakan logger slog JSON standar proyek (standar 1.3, skill logging).
package logging

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
)

type ctxKey struct{}

// sensitiveWords: kata dalam nama field yang membuat nilainya selalu disensor (L7). Nama field dipecah per kata
// (pemisah selain huruf/angka), sehingga "api_token" tersensor tetapi "shipping_method" tidak.
var sensitiveWords = map[string]bool{
	"password": true, "passwd": true, "secret": true, "token": true, "authorization": true, "cookie": true,
	"signature": true, "cvv": true, "otp": true, "pin": true, "apikey": true,
}

// sensitivePairs: dua kata berurutan yang sensitif bersama-sama.
var sensitivePairs = map[[2]string]bool{{"api", "key"}: true, {"card", "number"}: true}

func isSensitive(key string) bool {
	words := strings.FieldsFunc(strings.ToLower(key), func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9')
	})
	for i, w := range words {
		if sensitiveWords[w] || (i > 0 && sensitivePairs[[2]string{words[i-1], w}]) {
			return true
		}
	}
	return false
}

// New membuat logger JSON dengan field layanan wajib (L3) dan redaksi (L7).
func New(w io.Writer, level, service, version, env string) (*slog.Logger, error) {
	var lv slog.Level
	if err := lv.UnmarshalText([]byte(level)); err != nil {
		return nil, fmt.Errorf("level log %q: %w", level, err)
	}
	h := slog.NewJSONHandler(w, &slog.HandlerOptions{Level: lv, ReplaceAttr: replace})
	return slog.New(h).With("service.name", service, "service.version", version, "deployment.environment", env), nil
}

func replace(groups []string, a slog.Attr) slog.Attr {
	if len(groups) == 0 && a.Key == slog.TimeKey {
		return slog.String("timestamp", a.Value.Time().UTC().Format("2006-01-02T15:04:05.000Z07:00"))
	}
	if isSensitive(a.Key) {
		return slog.String(a.Key, "[REDACTED]")
	}
	return a
}

// WithLogger menyimpan logger di context.
func WithLogger(ctx context.Context, l *slog.Logger) context.Context {
	return context.WithValue(ctx, ctxKey{}, l)
}

// From mengambil logger dari context; bila tidak ada, mengembalikan slog.Default().
func From(ctx context.Context) *slog.Logger {
	if l, ok := ctx.Value(ctxKey{}).(*slog.Logger); ok {
		return l
	}
	return slog.Default()
}
