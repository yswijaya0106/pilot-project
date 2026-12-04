package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/yswijaya0106/pilot-project/internal/platform/apperr"
	"github.com/yswijaya0106/pilot-project/internal/platform/logging"
)

// WriteJSON menulis v sebagai JSON dengan status yang diberikan.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v) // klien yang memutus koneksi tidak bisa ditangani di sini
}

// WriteError menulis error sebagai `{"error":{"code","message"}}`. Error selain *apperr.Error menjadi INTERNAL
// (atau UNAVAILABLE untuk timeout) dan dicatat sekali di sini (standar 1.3 L6); detailnya tidak dikirim ke klien.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	var ae *apperr.Error
	switch {
	case errors.As(err, &ae):
	case errors.Is(err, context.DeadlineExceeded):
		ae = apperr.New(apperr.Unavailable, "permintaan melebihi batas waktu")
		logging.From(r.Context()).WarnContext(r.Context(), "request timeout", "error.code", string(ae.Code))
	default:
		ae = apperr.New(apperr.Internal, "terjadi kesalahan internal")
		logging.From(r.Context()).ErrorContext(r.Context(), "request failed",
			"error.code", string(ae.Code), "error.message", err.Error())
	}
	writeErrorBody(w, ae)
}

func writeErrorBody(w http.ResponseWriter, ae *apperr.Error) {
	body := map[string]any{"code": string(ae.Code), "message": ae.Message}
	for k, v := range ae.Details {
		if k != "code" && k != "message" {
			body[k] = v
		}
	}
	WriteJSON(w, apperr.HTTPStatus(ae.Code), map[string]any{"error": body})
}
