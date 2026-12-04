package httpx

import (
	"context"
	"fmt"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/yswijaya0106/pilot-project/internal/platform/apperr"
	"github.com/yswijaya0106/pilot-project/internal/platform/logging"
)

// recorder mencatat status dan ukuran respons untuk access log.
type recorder struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (r *recorder) WriteHeader(code int) {
	if r.status == 0 {
		r.status = code
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *recorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	n, err := r.ResponseWriter.Write(b)
	r.bytes += n
	return n, err
}

type metrics struct{ duration *prometheus.HistogramVec }

func newMetrics(reg prometheus.Registerer) *metrics {
	if reg == nil {
		reg = prometheus.DefaultRegisterer
	}
	h := prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "http_request_duration_seconds",
		Help:    "Durasi request HTTP per route dan status.",
		Buckets: []float64{.005, .01, .025, .05, .1, .2, .5, 1, 2},
	}, []string{"method", "route", "status"})
	reg.MustRegister(h)
	return &metrics{duration: h}
}

// routeBox menerima pola route dari lapisan terdalam. ServeMux mengisi r.Pattern pada salinan request yang ia
// terima, bukan pada request milik middleware luar, jadi polanya perlu disampaikan lewat context.
type routeBox struct{ pattern string }

type routeKey struct{}

// captureRoute dipasang tepat di luar ServeMux dan menyalin r.Pattern ke routeBox, juga saat handler panic.
func captureRoute(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if box, ok := r.Context().Value(routeKey{}).(*routeBox); ok {
				box.pattern = r.Pattern
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// route mengembalikan template route dari pola ServeMux (mis. "/v1/products/{id}"), bukan path mentah,
// supaya ID dan data di path tidak masuk log dan label metrik tidak meledak.
func route(box *routeBox) string {
	p := box.pattern
	if p == "" {
		return "unmatched"
	}
	if i := strings.IndexByte(p, ' '); i >= 0 {
		p = p[i+1:]
	}
	return p
}

// withAccessLog menulis tepat satu access log per request (standar 1.3 L10) dan mencatat metrik latency.
func withAccessLog(next http.Handler, m *metrics) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &recorder{ResponseWriter: w}
		box := &routeBox{}
		next.ServeHTTP(rec, r.WithContext(context.WithValue(r.Context(), routeKey{}, box)))
		if rec.status == 0 {
			rec.status = http.StatusOK
		}
		elapsed := time.Since(start)
		rt := route(box)
		m.duration.WithLabelValues(r.Method, rt, strconv.Itoa(rec.status)).Observe(elapsed.Seconds())
		logging.From(r.Context()).InfoContext(r.Context(), "http request",
			"http.method", r.Method,
			"http.route", rt,
			"http.status_code", rec.status,
			"http.response.body.size", rec.bytes,
			"duration_ms", float64(elapsed.Microseconds())/1000,
		)
	})
}

// withRecover mengubah panic menjadi 500 INTERNAL dan satu log ERROR berisi stack trace.
func withRecover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			if v == http.ErrAbortHandler { //nolint:errorlint // nilai sentinel yang di-panic oleh net/http
				panic(v)
			}
			logging.From(r.Context()).ErrorContext(r.Context(), "panic recovered",
				"error.code", string(apperr.Internal),
				"error.message", fmt.Sprint(v),
				"error.stack", string(debug.Stack()),
			)
			writeErrorBody(w, apperr.New(apperr.Internal, "terjadi kesalahan internal"))
		}()
		next.ServeHTTP(w, r)
	})
}

// withTimeout membatasi waktu request lewat context; handler dan query DB wajib menghormati ctx.
func withTimeout(next http.Handler, d time.Duration) http.Handler {
	if d <= 0 {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), d)
		defer cancel()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
