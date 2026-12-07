package complaint

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Status dan alasan triase (spec 004, migrasi 0006).
const (
	StatusReceived   = "RECEIVED"
	StatusClassified = "CLASSIFIED"
	StatusTriage     = "PERLU_TRIASE"

	ReasonLowConfidence  = "LOW_CONFIDENCE"
	ReasonInvalidOutput  = "INVALID_OUTPUT"
	ReasonPIIInOutput    = "PII_IN_OUTPUT"
	ReasonProviderFailed = "PROVIDER_FAILED"

	// ConfidenceThreshold: di bawah ini keluhan masuk triase manual (G1).
	ConfidenceThreshold = 0.6
	maxSummaryRunes     = 200
)

var (
	// ErrInvalidOutput: keluaran model tidak sesuai skema → triase, tanpa retry (perilaku model).
	ErrInvalidOutput = errors.New("keluaran model tidak sesuai skema")
	// ErrEmptyOutput: konten kosong/spasi (JSON mode DeepSeek mengganti non-JSON dengan spasi) → gagal sementara.
	ErrEmptyOutput = errors.New("keluaran model kosong")

	categories = map[string]bool{"PEMBAYARAN": true, "PENGIRIMAN": true, "PRODUK_RUSAK": true, "SALAH_ITEM": true,
		"PENGEMBALIAN_DANA": true, "AKUN_DATA": true, "LAINNYA": true}
	priorities = map[string]bool{"TINGGI": true, "NORMAL": true}
	outputKeys = map[string]bool{"kategori": true, "prioritas": true, "keyakinan": true, "ringkasan": true}
)

// Categories mengembalikan daftar kategori sah, terurut (dipakai validasi set eval).
func Categories() []string { return slices.Sorted(maps.Keys(categories)) }

// Priorities mengembalikan daftar prioritas sah, terurut (dipakai validasi set eval).
func Priorities() []string { return slices.Sorted(maps.Keys(priorities)) }

// Result adalah keluaran klasifikasi yang lolos validasi skema.
type Result struct {
	Category   string
	Priority   string
	Confidence float64
	Summary    string
}

type outputJSON struct {
	Category   *string  `json:"kategori"`
	Priority   *string  `json:"prioritas"`
	Confidence *float64 `json:"keyakinan"`
	Summary    *string  `json:"ringkasan"`
}

// ParseOutput memvalidasi keluaran model secara ketat (A5): tepat satu objek, hanya key kontrak dengan ejaan persis
// tanpa duplikat, semua field wajib, enum, keyakinan 0–1, ringkasan 1–200 karakter.
func ParseOutput(content string) (Result, error) {
	if strings.TrimSpace(content) == "" {
		return Result{}, ErrEmptyOutput
	}
	body := []byte(content)
	if !exactKeys(body) {
		return Result{}, ErrInvalidOutput
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	var o outputJSON
	if err := dec.Decode(&o); err != nil {
		return Result{}, ErrInvalidOutput
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return Result{}, ErrInvalidOutput
	}
	return o.result()
}

// result memeriksa field wajib, enum, rentang keyakinan, dan panjang ringkasan (dalam karakter, bukan byte).
func (o outputJSON) result() (Result, error) {
	if o.Category == nil || o.Priority == nil || o.Confidence == nil || o.Summary == nil {
		return Result{}, ErrInvalidOutput
	}
	// Rentang dicek pada nilai asli (1.004 bukan keyakinan sah), lalu dibulatkan ke 2 desimal (sama dengan
	// numeric(3,2)) sebelum ambang, agar nilai tersimpan = nilai yang diputuskan.
	if *o.Confidence < 0 || *o.Confidence > 1 {
		return Result{}, ErrInvalidOutput
	}
	conf := math.Round(*o.Confidence*100) / 100
	r := Result{Category: *o.Category, Priority: *o.Priority, Confidence: conf, Summary: strings.TrimSpace(*o.Summary)}
	if !r.valid() {
		return Result{}, ErrInvalidOutput
	}
	return r, nil
}

func (r Result) valid() bool {
	n := utf8.RuneCountInString(r.Summary)
	return categories[r.Category] && priorities[r.Priority] && r.Confidence >= 0 && r.Confidence <= 1 &&
		n >= 1 && n <= maxSummaryRunes && printableText(r.Summary)
}

// printableText: tanpa karakter kontrol (termasuk NUL yang ditolak PostgreSQL), karakter format tak terlihat
// (zero-width, bidi override), atau U+FFFD dari UTF-8 rusak (review security T1, P3).
func printableText(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == utf8.RuneError {
			return false
		}
	}
	return true
}

// Decide menentukan status dari keluaran yang valid: ringkasan berisi data pribadi → triase (ringkasan dibuang);
// keyakinan di bawah ambang → triase; selain itu CLASSIFIED.
func Decide(r Result, c Customer) (status, reason string) {
	if ContainsPII(r.Summary, c) {
		return StatusTriage, ReasonPIIInOutput
	}
	if r.Confidence < ConfidenceThreshold {
		return StatusTriage, ReasonLowConfidence
	}
	return StatusClassified, ""
}

func exactKeys(body []byte) bool {
	dec := json.NewDecoder(bytes.NewReader(body))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return false
	}
	seen := map[string]bool{}
	for dec.More() {
		tok, err := dec.Token()
		key, ok := tok.(string)
		if err != nil || !ok || !outputKeys[key] || seen[key] {
			return false
		}
		seen[key] = true
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			return false
		}
	}
	return true
}
