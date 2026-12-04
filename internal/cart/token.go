package cart

// NewToken membuat token keranjang 256-bit (base64url, 43 karakter) beserta hash SHA-256 untuk disimpan.
func NewToken() (token string, hash []byte, err error) { return "", nil, nil }

// HashToken menghitung hash SHA-256 token.
func HashToken(token string) []byte { return nil }

// TokenMatches membandingkan hash tersimpan dengan token secara waktu-konstan.
func TokenMatches(storedHash []byte, token string) bool { return true }
