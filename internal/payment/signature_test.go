package payment

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"
)

const testSecret = "rahasia-uji-sintetis-0123456789abcdef" // sintetis, ≥ 32 byte

var fixedNow = time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)

func fixedVerifier(secret string) Verifier {
	return NewVerifier(secret, func() time.Time { return fixedNow })
}

// TC-003-6 (AC-003-3): hanya tanda tangan yang benar lolos.
func TestTC003_6_SignatureVerification(t *testing.T) {
	v := fixedVerifier(testSecret)
	ts := strconv.FormatInt(fixedNow.Unix(), 10)
	body := []byte(`{"event_id":"evt-1"}`)
	good := Sign(testSecret, ts, body)
	if err := v.Verify(ts, good, body); err != nil {
		t.Fatalf("tanda tangan benar ditolak: %v", err)
	}
	flip := []byte(good)
	if flip[10] == 'a' {
		flip[10] = 'b'
	} else {
		flip[10] = 'a'
	}
	cases := map[string]string{
		"salah satu karakter": string(flip),
		"rahasia lain":        Sign(testSecret+"x", ts, body),
		"kosong":              "",
		"bukan hex":           strings.Repeat("z", 64),
		"huruf besar":         strings.ToUpper(good),
		"terpotong":           good[:63],
	}
	for name, sig := range cases {
		if err := v.Verify(ts, sig, body); !errors.Is(err, ErrInvalidSignature) {
			t.Errorf("%s: err = %v, ingin ErrInvalidSignature", name, err)
		}
	}
	if err := v.Verify(ts, good, append(body, ' ')); !errors.Is(err, ErrInvalidSignature) {
		t.Errorf("body diubah: err = %v", err)
	}
}

// TC-003-7 (AC-003-3): jendela waktu ±5 menit; timestamp bukan angka ditolak.
func TestTC003_7_TimestampWindow(t *testing.T) {
	v := fixedVerifier(testSecret)
	body := []byte(`{}`)
	at := func(d time.Duration) string { return strconv.FormatInt(fixedNow.Add(d).Unix(), 10) }
	for _, d := range []time.Duration{-299 * time.Second, 299 * time.Second, 0} {
		ts := at(d)
		if err := v.Verify(ts, Sign(testSecret, ts, body), body); err != nil {
			t.Errorf("selisih %v ditolak: %v", d, err)
		}
	}
	for _, ts := range []string{at(-301 * time.Second), at(301 * time.Second), "abc", "", "-5", "1e9", "1234567890123"} {
		if err := v.Verify(ts, Sign(testSecret, ts, body), body); !errors.Is(err, ErrInvalidSignature) {
			t.Errorf("timestamp %q diterima: %v", ts, err)
		}
	}
}

// Verifier dengan rahasia kosong menolak semua (tidak pernah HMAC dengan kunci kosong).
func TestVerifierWithoutSecretRejectsAll(t *testing.T) {
	v := fixedVerifier("")
	ts := strconv.FormatInt(fixedNow.Unix(), 10)
	if err := v.Verify(ts, Sign("", ts, nil), nil); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("rahasia kosong: err = %v", err)
	}
}

// Tabel keputusan webhook (plan 003 LLD) lengkap: status pembayaran × status event × jumlah cocok × status order.
func TestDecideTable(t *testing.T) {
	pend := locked{OrderStatus: "PENDING_PAYMENT", PayStatus: StatusPending, Amount: 1000, Currency: "IDR"}
	paid := Event{Status: StatusPaid, Amount: 1000, Currency: "IDR"}
	failed := Event{Status: StatusFailed, Amount: 1000, Currency: "IDR"}
	with := func(st locked, f func(*locked)) locked { f(&st); return st }
	cases := []struct {
		name   string
		st     locked
		ev     Event
		next   string
		result string
		mark   bool
	}{
		{"PAID cocok", pend, paid, StatusPaid, ResultProcessed, true},
		{"FAILED", pend, failed, StatusFailed, ResultProcessed, false},
		{"jumlah beda", pend, Event{Status: StatusPaid, Amount: 999, Currency: "IDR"}, StatusMismatch, ResultMismatch, false},
		{"mata uang beda", pend, Event{Status: StatusPaid, Amount: 1000, Currency: "USD"}, StatusMismatch, ResultMismatch, false},
		{"FAILED jumlah beda tetap FAILED", pend, Event{Status: StatusFailed, Amount: 1, Currency: "USD"}, StatusFailed, ResultProcessed, false},
		{"PAID, order EXPIRED, payment PENDING", with(pend, func(s *locked) { s.OrderStatus = "EXPIRED" }), paid, StatusPaidLate, ResultPaidLate, false},
		{"PAID, payment EXPIRED", with(pend, func(s *locked) { s.PayStatus = StatusExpired; s.OrderStatus = "EXPIRED" }), paid, StatusPaidLate, ResultPaidLate, false},
		{"FAILED, payment EXPIRED", with(pend, func(s *locked) { s.PayStatus = StatusExpired }), failed, "", ResultIgnored, false},
		{"PAID, payment PAID", with(pend, func(s *locked) { s.PayStatus = StatusPaid }), paid, "", ResultIgnored, false},
		{"PAID, payment FAILED", with(pend, func(s *locked) { s.PayStatus = StatusFailed }), paid, "", ResultIgnored, false},
		{"PAID, payment MISMATCH", with(pend, func(s *locked) { s.PayStatus = StatusMismatch }), paid, "", ResultIgnored, false},
		{"PAID, payment PAID_LATE", with(pend, func(s *locked) { s.PayStatus = StatusPaidLate }), paid, "", ResultIgnored, false},
	}
	for _, c := range cases {
		d := decide(c.st, c.ev)
		if d.Next != c.next || d.Result != c.result || d.MarkOrderPaid != c.mark || d.Reason == "" {
			t.Errorf("%s: %+v", c.name, d)
		}
	}
}
