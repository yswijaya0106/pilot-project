package payment

import (
	"context"
	"errors"
	"net/http"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/yswijaya0106/pilot-project/internal/idempotency"
	"github.com/yswijaya0106/pilot-project/internal/order"
	"github.com/yswijaya0106/pilot-project/internal/platform/apperr"
	"github.com/yswijaya0106/pilot-project/internal/platform/httpx"
	"github.com/yswijaya0106/pilot-project/internal/platform/ids"
	"github.com/yswijaya0106/pilot-project/internal/platform/logging"
)

// Payments adalah bagian Service yang dibutuhkan handler.
type Payments interface {
	Start(ctx context.Context, orderID, token, key string) (StartResult, error)
	Webhook(ctx context.Context, ev Event) (Outcome, error)
}

// Handler melayani endpoint pembayaran (contracts/payment.yaml).
type Handler struct {
	svc      Payments
	verifier Verifier
	results  *prometheus.CounterVec
	webhooks *prometheus.CounterVec
}

// NewHandler membuat Handler dan mendaftarkan metrik payment_start_total dan webhook_result_total ke reg.
func NewHandler(svc Payments, verifier Verifier, reg prometheus.Registerer) *Handler {
	c := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "payment_start_total",
		Help: "Hasil mulai bayar: created, replayed, not_payable, in_progress, not_found, invalid, error.",
	}, []string{"result"})
	wh := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "webhook_result_total",
		Help: "Hasil webhook: processed, duplicate, invalid_signature, unknown_reference, mismatch, paid_late, ignored, invalid, error.",
	}, []string{"result"})
	reg.MustRegister(c, wh)
	return &Handler{svc: svc, verifier: verifier, results: c, webhooks: wh}
}

// Register memasang route pembayaran ke mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/orders/{id}/payments", h.start)
	mux.HandleFunc("POST /v1/webhooks/fakepay", h.webhook)
}

func (h *Handler) start(w http.ResponseWriter, r *http.Request) {
	orderID := r.PathValue("id")
	if !ids.Valid(orderID) {
		h.fail(w, r, "invalid", invalid("id"))
		return
	}
	key := r.Header.Get("Idempotency-Key")
	if !order.ValidKey(key) {
		h.fail(w, r, "invalid", invalid("Idempotency-Key"))
		return
	}
	token, ok := httpx.BearerToken(r)
	if !ok {
		h.fail(w, r, "not_found", ErrOrderNotFound)
		return
	}
	res, err := h.svc.Start(r.Context(), orderID, token, key)
	if err != nil {
		h.fail(w, r, "", err)
		return
	}
	result := "created"
	if res.Replayed {
		result = "replayed"
	} else {
		logging.From(r.Context()).InfoContext(r.Context(), "payment started",
			"payment_id", res.Payment.ID, "order_id", orderID, "amount", res.Payment.Amount)
	}
	h.results.WithLabelValues(result).Inc()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_, _ = w.Write(res.Body) // body identik untuk replay (TC-003-2)
}

func invalid(fields ...string) *apperr.Error {
	return apperr.New(apperr.Validation, "input tidak valid").WithDetails("fields", fields)
}

// sentinels memetakan error domain ke label metrik dan error klien (plan 003, kontrak error).
var sentinels = []struct {
	err    error
	result string
	mapped func() error
}{
	{ErrOrderNotFound, "not_found", func() error { return apperr.New(apperr.OrderNotFound, "order tidak ditemukan") }},
	{ErrOrderNotPayable, "not_payable", func() error {
		return apperr.New(apperr.OrderNotPayable, "order tidak bisa dibayar (sudah dibayar atau kedaluwarsa)")
	}},
	{ErrPaymentInProgress, "in_progress", func() error {
		return apperr.New(apperr.PaymentInProgress, "sudah ada pembayaran aktif untuk order ini")
	}},
	// Klaim dan penyelesaian key ada di satu transaksi, jadi IN_PROGRESS tidak terlihat dari luar; bila tetap
	// terjadi, perlakukan sebagai pembayaran yang sedang berjalan (kode di kontrak).
	{idempotency.ErrInProgress, "in_progress", func() error {
		return apperr.New(apperr.PaymentInProgress, "permintaan sedang diproses; ulangi dengan key yang sama")
	}},
	{idempotency.ErrKeyReused, "invalid", func() error {
		return apperr.New(apperr.IdempotencyKeyReused, "idempotency key sudah dipakai untuk permintaan lain")
	}},
	{ErrUnavailable, "error", func() error {
		return apperr.New(apperr.Unavailable, "order sedang sibuk; ulangi dengan key yang sama")
	}},
}

func (h *Handler) fail(w http.ResponseWriter, r *http.Request, result string, err error) {
	mapped := err
	for _, s := range sentinels {
		if errors.Is(err, s.err) {
			mapped = s.mapped()
			if result == "" {
				result = s.result
			}
			break
		}
	}
	if result == "" {
		result = "error"
	}
	h.results.WithLabelValues(result).Inc()
	httpx.WriteError(w, r, mapped)
}
