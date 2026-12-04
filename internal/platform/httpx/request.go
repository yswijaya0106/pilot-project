package httpx

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/yswijaya0106/pilot-project/internal/platform/apperr"
)

// MaxBodyBytes adalah batas ukuran body request JSON (plan 002, threat model D).
const MaxBodyBytes = 16 << 10

// maxTokenLen membatasi panjang token Bearer yang diproses; token keranjang 43 karakter.
const maxTokenLen = 128

// DecodeJSON membaca body JSON berukuran ≤ MaxBodyBytes ke v; field tak dikenal dan lebih dari satu objek ditolak.
// Semua kegagalan dikembalikan sebagai *apperr.Error VALIDATION_ERROR tanpa menyebut isi body.
func DecodeJSON(w http.ResponseWriter, r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, MaxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return apperr.New(apperr.Validation, "body melebihi 16 KB")
		}
		return apperr.New(apperr.Validation, "body bukan JSON yang sesuai kontrak")
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return apperr.New(apperr.Validation, "body harus berisi tepat satu objek JSON")
	}
	return nil
}

// BearerToken mengambil token dari header `Authorization: Bearer <token>`; ok=false bila tidak ada atau formatnya salah.
// Hanya karakter base64url yang diterima sehingga nilai aneh tidak pernah sampai ke query.
func BearerToken(r *http.Request) (token string, ok bool) {
	scheme, tok, found := strings.Cut(r.Header.Get("Authorization"), " ")
	if !found || !strings.EqualFold(scheme, "Bearer") || tok == "" || len(tok) > maxTokenLen {
		return "", false
	}
	if strings.IndexFunc(tok, func(c rune) bool { return !isBase64URL(c) }) >= 0 {
		return "", false
	}
	return tok, true
}

func isBase64URL(c rune) bool {
	return 'A' <= c && c <= 'Z' || 'a' <= c && c <= 'z' || '0' <= c && c <= '9' || c == '-' || c == '_'
}
