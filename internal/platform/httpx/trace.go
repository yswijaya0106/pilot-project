package httpx

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net/http"
	"strings"

	"github.com/yswijaya0106/pilot-project/internal/platform/logging"
)

// Trace menyimpan identitas trace W3C sebuah request.
type Trace struct {
	TraceID string
	SpanID  string
}

type traceKey struct{}

// TraceFrom mengambil Trace dari context.
func TraceFrom(ctx context.Context) Trace {
	t, _ := ctx.Value(traceKey{}).(Trace)
	return t
}

// ParseTraceparent mem-parsing header W3C `traceparent` versi 00. ok=false bila header kosong atau tidak valid.
func ParseTraceparent(h string) (traceID, parentID string, ok bool) {
	parts := strings.Split(h, "-")
	if len(parts) != 4 || parts[0] != "00" || !isHex(parts[3], 2) {
		return "", "", false
	}
	if !isHex(parts[1], 32) || !isHex(parts[2], 16) || allZero(parts[1]) || allZero(parts[2]) {
		return "", "", false
	}
	return parts[1], parts[2], true
}

func isHex(s string, n int) bool {
	if len(s) != n {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func allZero(s string) bool { return strings.Trim(s, "0") == "" }

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b) // crypto/rand.Read tidak pernah gagal sejak Go 1.24
	return hex.EncodeToString(b)
}

// withTrace memakai trace_id dari traceparent yang valid atau membuat yang baru, membuat span_id baru,
// lalu menyimpan logger yang membawa keduanya di context (standar 1.3 L4).
func withTrace(next http.Handler, base *slog.Logger) http.Handler {
	if base == nil {
		base = slog.Default()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		traceID, _, ok := ParseTraceparent(r.Header.Get("traceparent"))
		if !ok {
			traceID = randomHex(16)
		}
		t := Trace{TraceID: traceID, SpanID: randomHex(8)}
		w.Header().Set("traceparent", "00-"+t.TraceID+"-"+t.SpanID+"-01")
		ctx := context.WithValue(r.Context(), traceKey{}, t)
		ctx = logging.WithLogger(ctx, base.With("trace_id", t.TraceID, "span_id", t.SpanID))
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
