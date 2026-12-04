package payment

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"time"
)

// SignatureWindow adalah selisih maksimum timestamp webhook dari jam server (REQ-003-2).
const SignatureWindow = 5 * time.Minute

// ErrInvalidSignature: tanda tangan atau timestamp webhook tidak valid (401 INVALID_SIGNATURE).
var ErrInvalidSignature = errors.New("tanda tangan webhook tidak valid")

// Verifier memeriksa X-Fakepay-Timestamp dan X-Fakepay-Signature (kontrak payment.yaml).
type Verifier struct {
	secret []byte
	now    func() time.Time
}

// NewVerifier membuat Verifier; now diinjeksi agar jendela waktu bisa diuji.
func NewVerifier(secret string, now func() time.Time) Verifier {
	return Verifier{secret: []byte(secret), now: now}
}

// Sign = hex(HMAC-SHA256(secret, timestamp + "." + body)), huruf kecil.
func Sign(secret, timestamp string, body []byte) string {
	return hex.EncodeToString(mac([]byte(secret), timestamp, body))
}

func mac(secret []byte, timestamp string, body []byte) []byte {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte(timestamp))
	m.Write([]byte{'.'})
	m.Write(body)
	return m.Sum(nil)
}

// Verify menerima hanya timestamp 1–12 digit dalam ±5 menit dan tanda tangan 64 hex huruf kecil yang cocok
// (perbandingan waktu-konstan). Rahasia kosong menolak semua.
func (v Verifier) Verify(timestamp, signature string, body []byte) error {
	if len(v.secret) == 0 || !digits(timestamp, 1, 12) || !lowerHex(signature, 64) {
		return ErrInvalidSignature
	}
	sec, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return ErrInvalidSignature
	}
	if d := v.now().Sub(time.Unix(sec, 0)); d > SignatureWindow || d < -SignatureWindow {
		return ErrInvalidSignature
	}
	got, err := hex.DecodeString(signature)
	if err != nil || !hmac.Equal(got, mac(v.secret, timestamp, body)) {
		return ErrInvalidSignature
	}
	return nil
}

func digits(s string, minLen, maxLen int) bool {
	if len(s) < minLen || len(s) > maxLen {
		return false
	}
	for _, c := range []byte(s) {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func lowerHex(s string, n int) bool {
	if len(s) != n {
		return false
	}
	for _, c := range []byte(s) {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}
