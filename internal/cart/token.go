package cart

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
)

const tokenBytes = 32 // 256-bit (plan 002, threat model S)

// NewToken membuat token keranjang 256-bit (base64url, 43 karakter) beserta hash SHA-256 untuk disimpan.
func NewToken() (token string, hash []byte, err error) {
	b := make([]byte, tokenBytes)
	if _, err := rand.Read(b); err != nil {
		return "", nil, fmt.Errorf("buat token: %w", err)
	}
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, HashToken(token), nil
}

// HashToken menghitung hash SHA-256 token.
func HashToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// TokenMatches membandingkan hash tersimpan dengan token secara waktu-konstan.
func TokenMatches(storedHash []byte, token string) bool {
	if len(storedHash) != sha256.Size || token == "" {
		return false
	}
	return subtle.ConstantTimeCompare(storedHash, HashToken(token)) == 1
}
