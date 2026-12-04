package payment

import (
	"context"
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
		h.webhookFail(w, r, "", false, "invalid", "body melebihi 16 KB atau tidak terbaca",
			apperr.New(apperr.Validation, "body melebihi 16 KB"))
		return
	}
	if err := h.verifier.Verify(r.Header.Get("X-Fakepay-Timestamp"), r.Header.Get("X-Fakepay-Signature"), body); err != nil {
		// event_id dari body yang belum terverifikasi tidak dicatat: penyerang bisa memalsukan event_id event asli.
		h.webhookFail(w, r, "", false, "invalid_signature", "tanda tangan atau timestamp tidak valid",
			apperr.New(apperr.InvalidSignature, "tanda tangan webhook tidak valid"))
		return
	}
	ev, err := ParseEvent(body)
	if err != nil {
		h.webhookFail(w, r, parsedEventID(body), true, "invalid", "body tidak sesuai kontrak",
			apperr.New(apperr.Validation, "body webhook tidak sesuai kontrak"))
		return
	}
	out, err := h.svc.Webhook(ctx, ev)
	if err != nil {
		h.webhookError(w, r, ev, err)
		return
	}
	h.webhooks.WithLabelValues(out.Result).Inc()
	attrs := []any{"event_id", ev.EventID, "verified", true, "result", out.Result, "reason", out.Reason, "event_status", ev.Status}
	if out.PaymentID != "" {
		attrs = append(attrs, "payment_id", out.PaymentID)
	}
	if out.Result == ResultMismatch || out.Result == ResultPaidLate {
		// Jumlah yang benar-benar dibayar untuk refund CS (bukan data pribadi; juga di webhook_events).
		attrs = append(attrs, "amount", ev.Amount, "currency", ev.Currency)
	}
	logging.From(ctx).InfoContext(ctx, "webhook", attrs...)
	httpx.WriteJSON(w, http.StatusOK, map[string]bool{"received": true})
}

// webhookError: 503 untuk kunci sibuk/timeout (aman diulang), selain itu 500. Tepat satu baris log "webhook"
// (pesan error di sana); respons memakai apperr agar httpx.WriteError tidak menulis baris log kedua (AC-003-12).
func (h *Handler) webhookError(w http.ResponseWriter, r *http.Request, ev Event, err error) {
	result, reason := "error", "gagal diproses; penyedia akan mengirim ulang"
	mapped := apperr.New(apperr.Internal, "terjadi kesalahan internal")
	if errors.Is(err, ErrUnavailable) || errors.Is(err, context.DeadlineExceeded) {
		result, reason = "unavailable", "kunci sibuk atau batas waktu; penyedia akan mengirim ulang"
		mapped = apperr.New(apperr.Unavailable, "sedang sibuk; kirim ulang")
	}
	h.webhooks.WithLabelValues(result).Inc()
	logging.From(r.Context()).ErrorContext(r.Context(), "webhook", "event_id", ev.EventID, "verified", true,
		"result", result, "reason", reason, "error.message", err.Error())
	httpx.WriteError(w, r, mapped)
}

func (h *Handler) webhookFail(w http.ResponseWriter, r *http.Request, eventID string, verified bool, result, reason string, err *apperr.Error) {
	h.webhooks.WithLabelValues(result).Inc()
	logging.From(r.Context()).WarnContext(r.Context(), "webhook", "event_id", eventID, "verified", verified, "result", result, "reason", reason)
	httpx.WriteError(w, r, err)
}

// parsedEventID mengambil event_id (≤ 100 karakter, tanpa karakter kontrol) dari body bertanda tangan valid yang
// gagal validasi, untuk korelasi dengan penyedia; "" bila tidak ada.
func parsedEventID(body []byte) string {
	var v struct {
		EventID string `json:"event_id"`
	}
	if json.Unmarshal(body, &v) != nil || len(v.EventID) > 100 || !printable(v.EventID) {
		return ""
	}
	return v.EventID
}
