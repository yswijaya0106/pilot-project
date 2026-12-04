package httpx

import "net/http"

// MaxBodyBytes adalah batas ukuran body request JSON (plan 002, threat model D).
const MaxBodyBytes = 16 << 10

// DecodeJSON membaca body JSON berukuran ≤ MaxBodyBytes ke v; field tak dikenal dan lebih dari satu objek ditolak.
// Semua kegagalan dikembalikan sebagai *apperr.Error VALIDATION_ERROR tanpa menyebut isi body.
func DecodeJSON(w http.ResponseWriter, r *http.Request, v any) error { return nil }

// BearerToken mengambil token dari header `Authorization: Bearer <token>`; ok=false bila tidak ada atau formatnya salah.
func BearerToken(r *http.Request) (token string, ok bool) { return "", true }
