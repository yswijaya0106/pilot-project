// Package ids memvalidasi ID publik (UUID) sebelum dipakai di query. Dipakai katalog, keranjang, dan order.
package ids

// Valid melaporkan apakah s adalah UUID kanonik (8-4-4-4-12 hex).
func Valid(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i := range len(s) {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if s[i] != '-' {
				return false
			}
		} else if !isHexDigit(s[i]) {
			return false
		}
	}
	return true
}

func isHexDigit(c byte) bool {
	return ('0' <= c && c <= '9') || ('a' <= c && c <= 'f') || ('A' <= c && c <= 'F')
}
