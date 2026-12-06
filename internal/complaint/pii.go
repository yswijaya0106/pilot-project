package complaint

import (
	"regexp"
	"strings"
	"unicode"
)

// Customer adalah data pelanggan order yang disamarkan secara eksak per token (REQ-004-4).
type Customer struct {
	Name, Email, Phone, Address string
}

// Pemisah yang diizinkan di antara digit: spasi/whitespace, titik, strip, garis miring, garis bawah, kurung.
const sep = `[\s.\-/_()]{0,3}`

var (
	emailRe = regexp.MustCompile(`[A-Za-z0-9._%+'-]+@[A-Za-z0-9.-]+\.[A-Za-z0-9-]{2,}`)
	// Telepon seluler Indonesia: +62 / 62 / 0, lalu 8xx; digit boleh dipisah (review security T1, P1).
	phoneRe     = regexp.MustCompile(`(?:\+?62|0)` + sep + `\(?8(?:` + sep + `\d){7,12}`)
	phoneFullRe = regexp.MustCompile(`^\(?(?:\+?62|0)` + sep + `\(?8(?:` + sep + `\d){7,12}$`)
	// Telepon rumah: kode area 0[2-7]x (atau +62/62 tanpa 0), lalu 6–8 digit (review agen CI PR #31).
	landlineRe = regexp.MustCompile(`\(?(?:\+?62` + sep + `|0)[2-7]\d{0,2}\)?(?:` + sep + `\d){6,8}`)
	// Deret angka ≥ 12 digit dengan pemisah.
	longDigitsRe = regexp.MustCompile(`\d(?:` + sep + `\d){11,}`)
	nonDigit     = regexp.MustCompile(`\D`)
)

// normalize menyeragamkan teks sebelum dicocokkan: karakter format tak terlihat (zero-width, bidi) dibuang,
// karakter ASCII fullwidth dan digit Unicode lain dipetakan ke ASCII, en/em dash menjadi strip.
func normalize(s string) string {
	return strings.Map(normalizeRune, s)
}

var dashes = map[rune]bool{'\u2013': true, '\u2014': true, '\u2010': true, '\u2011': true, '\u2212': true}

func normalizeRune(r rune) rune {
	switch {
	case unicode.Is(unicode.Cf, r):
		return -1
	case r >= 0xFF01 && r <= 0xFF5E: // fullwidth ASCII
		return r - 0xFEE0
	case dashes[r]:
		return '-'
	case unicode.IsDigit(r) && r > unicode.MaxASCII:
		return '0' + digitValue(r)
	}
	return r
}

// digitValue: nilai digit Unicode (Nd) — setiap blok digit Unicode berurutan 0–9.
func digitValue(r rune) rune {
	for d := rune(0); d <= 9; d++ {
		if !unicode.IsDigit(r - d) {
			return d - 1
		}
	}
	return 9
}

// MaskStored menyamarkan nomor kartu (13–19 digit yang lolos Luhn) dan NIK (16 digit) sebelum disimpan. Nomor resi
// yang menempel huruf, bagian UUID, dan telepon tetap utuh (keputusan PO 2026-12-06).
func MaskStored(text string) string {
	text = normalize(text)
	return replaceRuns(text, longDigitsRe, func(m string) bool {
		if phoneFullRe.MatchString(m) {
			return false
		}
		d := nonDigit.ReplaceAllString(m, "")
		return (len(d) >= 13 && len(d) <= 19 && luhn(d)) || nik(d)
	}, "[ANGKA]", true)
}

// MaskForModel menyamarkan teks sebelum dikirim ke penyedia: data pelanggan order (alamat, email, telepon, setiap
// token nama ≥ 3 huruf; tidak peka huruf besar-kecil, whitespace/tanda baca fleksibel), lalu email, telepon, dan
// semua deret angka ≥ 12 digit.
func MaskForModel(text string, c Customer) string {
	out := normalize(text)
	ms := customerMatchers(c)
	for _, m := range ms {
		if m.tag != "[NAMA]" {
			out = m.replace(out)
		}
	}
	out = emailRe.ReplaceAllString(out, "[EMAIL]") // sebelum token nama, agar email yang memuat nama tetap utuh tersamar
	for _, m := range ms {
		if m.tag == "[NAMA]" {
			out = m.replace(out)
		}
	}
	out = phoneRe.ReplaceAllString(out, "[TELEPON]")
	out = landlineRe.ReplaceAllString(out, "[TELEPON]")
	return longDigitsRe.ReplaceAllString(out, "[ANGKA]")
}

// ContainsPII melaporkan pola data pribadi atau data pelanggan order di teks (validasi ringkasan, REQ-004-3).
func ContainsPII(text string, c Customer) bool {
	text = normalize(text)
	if emailRe.MatchString(text) || phoneRe.MatchString(text) || landlineRe.MatchString(text) || longDigitsRe.MatchString(text) {
		return true
	}
	for _, m := range customerMatchers(c) {
		if m.re.MatchString(text) {
			return true
		}
	}
	return false
}

// matcher mencocokkan nilai pelanggan; grup 1 dan 3 adalah batas kata yang dipertahankan saat penggantian.
type matcher struct {
	re  *regexp.Regexp
	tag string
}

func (m matcher) replace(s string) string {
	for { // berulang karena batas kata ikut terpakai pada kecocokan yang bersebelahan ("Budi Budi")
		next := m.re.ReplaceAllString(s, "${1}"+m.tag+"${3}")
		if next == s {
			return s
		}
		s = next
	}
}

const (
	boundaryL = `(^|[^\p{L}\p{N}_])`
	boundaryR = `([^\p{L}\p{N}_]|$)`
)

func customerMatchers(c Customer) []matcher {
	var ms []matcher
	if re := phrase(addressPattern(c.Address)); re != nil {
		ms = append(ms, matcher{re, "[ALAMAT]"})
	}
	if re := phrase(regexp.QuoteMeta(strings.TrimSpace(normalize(c.Email)))); re != nil && strings.TrimSpace(c.Email) != "" {
		ms = append(ms, matcher{re, "[EMAIL]"})
	}
	if re := phrase(phonePattern(c.Phone)); re != nil {
		ms = append(ms, matcher{re, "[TELEPON]"})
	}
	for _, tok := range strings.Fields(normalize(c.Name)) {
		if len([]rune(tok)) >= 3 {
			ms = append(ms, matcher{phrase(regexp.QuoteMeta(tok)), "[NAMA]"})
		}
	}
	return ms
}

// phrase membungkus pola dengan batas kata Unicode, tidak peka huruf besar-kecil; nil bila pola kosong.
func phrase(p string) *regexp.Regexp {
	if p == "" {
		return nil
	}
	return regexp.MustCompile(`(?i)` + boundaryL + `(` + p + `)` + boundaryR)
}

// addressPattern: token huruf/angka alamat dengan whitespace/tanda baca fleksibel di antaranya; "Jl"/"Jalan" setara.
func addressPattern(addr string) string {
	toks := regexp.MustCompile(`[\p{L}\p{N}]+`).FindAllString(normalize(addr), -1)
	if len(toks) < 2 {
		return ""
	}
	parts := make([]string, len(toks))
	for i, t := range toks {
		if lt := strings.ToLower(t); lt == "jl" || lt == "jln" || lt == "jalan" {
			parts[i] = `(?:jl|jln|jalan)`
		} else {
			parts[i] = regexp.QuoteMeta(t)
		}
	}
	return strings.Join(parts, `[\s\p{P}]*`)
}

// phonePattern: digit telepon pelanggan (bentuk nasional, +62/62 setara 0) dengan pemisah di antara digit.
func phonePattern(phone string) string {
	d := nonDigit.ReplaceAllString(normalize(phone), "")
	switch {
	case strings.HasPrefix(d, "62"):
		d = d[2:]
	case strings.HasPrefix(d, "0"):
		d = d[1:]
	}
	if len(d) < 6 {
		return ""
	}
	parts := make([]string, len(d))
	for i, r := range d {
		parts[i] = string(r)
	}
	return `\(?(?:\+?62|0)` + sep + strings.Join(parts, sep)
}

// replaceRuns mengganti kecocokan re yang lolos keep; bila standalone, kecocokan yang menempel huruf (resi, UUID)
// dilewati.
func replaceRuns(s string, re *regexp.Regexp, keep func(string) bool, tag string, standalone bool) string {
	var b strings.Builder
	last := 0
	for _, loc := range re.FindAllStringIndex(s, -1) {
		m := s[loc[0]:loc[1]]
		if standalone && (adjacentLetter(s, loc[0], -1) || adjacentLetter(s, loc[1], 1)) {
			continue
		}
		if !keep(m) {
			continue
		}
		b.WriteString(s[last:loc[0]])
		b.WriteString(tag)
		last = loc[1]
	}
	b.WriteString(s[last:])
	return b.String()
}

func adjacentLetter(s string, i, dir int) bool {
	if dir < 0 {
		if i == 0 {
			return false
		}
		r := []rune(s[:i])
		return unicode.IsLetter(r[len(r)-1]) || r[len(r)-1] == '-'
	}
	if i >= len(s) {
		return false
	}
	r := []rune(s[i:])
	return unicode.IsLetter(r[0]) || r[0] == '-' // simetris dengan sisi kiri (review agen CI PR #31)
}

// nik: 16 digit berstruktur NIK — kode provinsi 11–94, tanggal lahir 01–31 (perempuan +40), bulan 01–12. Rekening
// 16 digit yang tidak berstruktur NIK tetap tersimpan (review agen CI PR #31).
func nik(d string) bool {
	if len(d) != 16 {
		return false
	}
	prov, day, month := atoi2(d[0:2]), atoi2(d[6:8]), atoi2(d[8:10])
	if day > 40 {
		day -= 40
	}
	return prov >= 11 && prov <= 94 && day >= 1 && day <= 31 && month >= 1 && month <= 12
}

func atoi2(s string) int { return int(s[0]-'0')*10 + int(s[1]-'0') }

// luhn: checksum nomor kartu pembayaran.
func luhn(d string) bool {
	sum, alt := 0, false
	for i := len(d) - 1; i >= 0; i-- {
		n := int(d[i] - '0')
		if alt {
			if n *= 2; n > 9 {
				n -= 9
			}
		}
		sum, alt = sum+n, !alt
	}
	return sum%10 == 0
}
