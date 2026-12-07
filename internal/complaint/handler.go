package complaint

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/yswijaya0106/pilot-project/internal/idempotency"
	"github.com/yswijaya0106/pilot-project/internal/order"
	"github.com/yswijaya0106/pilot-project/internal/platform/apperr"
	"github.com/yswijaya0106/pilot-project/internal/platform/httpx"
	"github.com/yswijaya0106/pilot-project/internal/platform/ids"
	"github.com/yswijaya0106/pilot-project/internal/platform/logging"
)

// Submitter adalah bagian Service yang dibutuhkan handler.
type Submitter interface {
	Submit(ctx context.Context, orderID, token, key, message, traceID string) (SubmitResult, error)
}

// Handler melayani endpoint keluhan (contracts/complaint.yaml).
type Handler struct {
	svc      Submitter
	received *prometheus.CounterVec
}

// NewHandler membuat Handler dan mendaftarkan metrik complaint_received_total ke reg.
func NewHandler(svc Submitter, reg prometheus.Registerer) *Handler {
	c := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "complaint_received_total",
		Help: "Hasil kirim keluhan: received, replayed, rate_limited, not_found, invalid, error.",
	}, []string{"result"})
	reg.MustRegister(c)
	return &Handler{svc: svc, received: c}
}

// Register memasang route keluhan ke mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/orders/{id}/complaints", h.submit)
}

type submitJSON struct {
	Message *string `json:"message"`
}

func (h *Handler) submit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	orderID := r.PathValue("id")
	if !ids.Valid(orderID) {
		h.fail(w, r, invalid("id"))
		return
	}
	key := r.Header.Get("Idempotency-Key")
	if !order.ValidKey(key) {
		h.fail(w, r, invalid("Idempotency-Key"))
		return
	}
	token, ok := httpx.BearerToken(r)
	if !ok {
		h.fail(w, r, ErrOrderNotFound)
		return
	}
	var in submitJSON
	if err := httpx.DecodeJSON(w, r, &in); err != nil || in.Message == nil || !ValidMessage(*in.Message) {
		h.fail(w, r, invalid("message"))
		return
	}
	res, err := h.svc.Submit(ctx, orderID, token, key, *in.Message, httpx.TraceFrom(ctx).TraceID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	result := "received"
	if res.Replayed {
		result = "replayed"
	} else {
		// Tanpa teks keluhan (data pribadi, standar 1.3 L7).
		logging.From(ctx).InfoContext(ctx, "complaint received", "complaint_id", res.Complaint.ID, "order_id", res.Complaint.OrderID)
	}
	h.received.WithLabelValues(result).Inc()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_, _ = w.Write(res.Body) // body identik untuk replay (AC-004-1)
}

func invalid(fields ...string) *apperr.Error {
	return apperr.New(apperr.Validation, "input tidak valid").WithDetails("fields", fields)
}

var sentinels = []struct {
	err    error
	result string
	mapped func() error
}{
	{ErrOrderNotFound, "not_found", func() error { return apperr.New(apperr.OrderNotFound, "order tidak ditemukan") }},
	{ErrRateLimited, "rate_limited", func() error {
		return apperr.New(apperr.RateLimited, "batas 5 keluhan per order per 24 jam tercapai")
	}},
	{ErrInvalidMessage, "invalid", func() error { return invalid("message") }},
	{idempotency.ErrKeyReused, "invalid", func() error {
		return apperr.New(apperr.IdempotencyKeyReused, "idempotency key sudah dipakai untuk isi berbeda")
	}},
	{idempotency.ErrInProgress, "error", func() error {
		return apperr.New(apperr.Unavailable, "permintaan sedang diproses; ulangi dengan key yang sama")
	}},
	{ErrUnavailable, "error", func() error {
		return apperr.New(apperr.Unavailable, "order sedang sibuk; ulangi dengan key yang sama")
	}},
}

func (h *Handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	result, mapped := "error", err
	var ae *apperr.Error
	if errors.As(err, &ae) && ae.Code == apperr.Validation {
		result = "invalid"
	}
	for _, s := range sentinels {
		if errors.Is(err, s.err) {
			result, mapped = s.result, s.mapped()
			break
		}
	}
	var rl *RateLimitedError
	switch {
	case errors.As(err, &rl):
		w.Header().Set("Retry-After", strconv.Itoa(rl.RetryAfter))
	case errors.Is(err, ErrUnavailable):
		w.Header().Set("Retry-After", "1") // kunci sibuk: aman diulang dengan key yang sama
	}
	h.received.WithLabelValues(result).Inc()
	httpx.WriteError(w, r, mapped)
}
