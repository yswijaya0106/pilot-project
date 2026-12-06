package complaint

import (
	"regexp"
	"strings"
)

// Customer adalah data pelanggan order yang disamarkan secara eksak (REQ-004-4).
type Customer struct {
	Name, Email, Phone, Address string
}

var (
	emailRe = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)
	// Telepon Indonesia: +62 / 62 / 0 lalu 8xx, digit boleh dipisah spasi atau tanda hubung.
	phoneRe     = regexp.MustCompile(`(?:\+62[ -]?|62|0)8(?:[ -]?\d){7,12}`)
	phoneFullRe = regexp.MustCompile(`^(?:\+62[ -]?|62|0)8(?:[ -]?\d){7,12}$`)
	// Deret angka ≥ 12 digit (kartu, rekening), boleh dipisah spasi atau tanda hubung.
	longDigitsRe = regexp.MustCompile(`\d(?:[ -]?\d){11,}`)
)

// MaskStored menyamarkan deret angka panjang sebelum disimpan. Nomor telepon tidak disamarkan di sini, karena
// kontak pelanggan memang sudah tersimpan di order (keputusan PO 2026-12-06: nomor kartu tidak pernah tersimpan).
func MaskStored(text string) string {
	return longDigitsRe.ReplaceAllStringFunc(text, func(m string) string {
		if phoneFullRe.MatchString(m) {
			return m
		}
		return "[ANGKA]"
	})
}

// MaskForModel menyamarkan teks sebelum dikirim ke penyedia: data pelanggan order secara eksak (tidak peka huruf
// besar-kecil), lalu email, telepon, dan deret angka panjang berdasarkan pola.
func MaskForModel(text string, c Customer) string {
	out := text
	for _, f := range []struct{ value, tag string }{
		{c.Address, "[ALAMAT]"}, {c.Email, "[EMAIL]"}, {c.Name, "[NAMA]"},
	} {
		if re := exactRe(f.value); re != nil {
			out = re.ReplaceAllString(out, f.tag)
		}
	}
	out = emailRe.ReplaceAllString(out, "[EMAIL]")
	out = phoneRe.ReplaceAllString(out, "[TELEPON]")
	return longDigitsRe.ReplaceAllString(out, "[ANGKA]")
}

// ContainsPII melaporkan pola data pribadi atau data pelanggan order di teks (validasi ringkasan, REQ-004-3).
func ContainsPII(text string, c Customer) bool {
	if emailRe.MatchString(text) || phoneRe.MatchString(text) || longDigitsRe.MatchString(text) {
		return true
	}
	for _, v := range []string{c.Name, c.Email, c.Address} {
		if re := exactRe(v); re != nil && re.MatchString(text) {
			return true
		}
	}
	return false
}

// exactRe mencocokkan nilai secara utuh (batas kata di awal dan akhir bila berupa huruf/angka), tidak peka huruf
// besar-kecil; nil bila nilai kosong.
func exactRe(v string) *regexp.Regexp {
	v = strings.TrimSpace(v)
	if len(v) < 3 {
		return nil
	}
	pattern := regexp.QuoteMeta(v)
	if isWord(v[0]) {
		pattern = `\b` + pattern
	}
	if isWord(v[len(v)-1]) {
		pattern += `\b`
	}
	return regexp.MustCompile(`(?i)` + pattern)
}

func isWord(b byte) bool {
	return b == '_' || (b >= '0' && b <= '9') || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}
