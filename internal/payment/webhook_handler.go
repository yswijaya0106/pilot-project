package payment

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/yswijaya0106/pilot-project/internal/platform/apperr"
	"github.com/yswijaya0106/pilot-project/internal/platform/httpx"
	"github.com/yswijaya0106/pilot-project/internal/platform/logging"
)

// webhook: body ≤ 16 KB → verifikasi tanda tangan & waktu (401 tanpa menyentuh DB) → parse (400) → proses.
// Tepat satu baris log "webhook" per permintaan: event_id, result, reason; tanpa body, tanda tangan, rahasia,
// provider_ref (AC-003-12).
func (h *Handler) webhook(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, httpx.MaxBodyBytes))
	if err != nil {
		h.webhookFail(w, r, "", "invalid", "body melebihi 16 KB atau tidak terbaca",
			apperr.New(apperr.Validation, "body melebihi 16 KB"))
		return
	}
	if err := h.verifier.Verify(r.Header.Get("X-Fakepay-Timestamp"), r.Header.Get("X-Fakepay-Signature"), body); err != nil {
		// event_id dari body yang BELUM terverifikasi: hanya untuk korelasi log, ditandai verified=false.
		h.webhookFail(w, r, unverifiedEventID(body), "invalid_signature", "tanda tangan atau timestamp tidak valid",
			apperr.New(apperr.InvalidSignature, "tanda tangan webhook tidak valid"))
		return
	}
	ev, err := ParseEvent(body)
	if err != nil {
		h.webhookFail(w, r, unverifiedEventID(body), "invalid", "body tidak sesuai kontrak",
			apperr.New(apperr.Validation, "body webhook tidak sesuai kontrak"))
		return
	}
	out, err := h.svc.Webhook(ctx, ev)
	if err != nil {
		result, reason, mapped := "error", "gagal diproses; penyedia akan mengirim ulang", err
		if errors.Is(err, ErrUnavailable) {
			result, reason = "unavailable", "kunci sibuk; penyedia akan mengirim ulang"
			mapped = apperr.New(apperr.Unavailable, "sedang sibuk; kirim ulang")
		}
		h.webhooks.WithLabelValues(result).Inc()
		logging.From(ctx).WarnContext(ctx, "webhook", "event_id", ev.EventID, "verified", true, "result", result, "reason", reason)
		httpx.WriteError(w, r, mapped)
		return
	}
	h.webhooks.WithLabelValues(out.Result).Inc()
	attrs := []any{"event_id", ev.EventID, "verified", true, "result", out.Result, "reason", out.Reason, "event_status", ev.Status}
	if out.PaymentID != "" {
		attrs = append(attrs, "payment_id", out.PaymentID)
	}
	logging.From(ctx).InfoContext(ctx, "webhook", attrs...)
	httpx.WriteJSON(w, http.StatusOK, map[string]bool{"received": true})
}

func (h *Handler) webhookFail(w http.ResponseWriter, r *http.Request, eventID, result, reason string, err *apperr.Error) {
	h.webhooks.WithLabelValues(result).Inc()
	logging.From(r.Context()).WarnContext(r.Context(), "webhook", "event_id", eventID, "verified", false, "result", result, "reason", reason)
	httpx.WriteError(w, r, err)
}

// unverifiedEventID mengambil event_id (≤ 100 karakter) dari body yang belum dipercaya; "" bila tidak ada.
func unverifiedEventID(body []byte) string {
	var v struct {
		EventID string `json:"event_id"`
	}
	if json.Unmarshal(body, &v) != nil || len(v.EventID) > 100 {
		return ""
	}
	return v.EventID
}
