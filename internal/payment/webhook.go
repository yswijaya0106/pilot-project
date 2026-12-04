package payment

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/jackc/pgx/v5"

	"github.com/yswijaya0106/pilot-project/internal/stock"
)

// Event adalah body webhook fakepay yang sudah divalidasi (kontrak payment.yaml).
type Event struct {
	EventID     string
	ProviderRef string
	Status      string // PAID | FAILED
	Amount      int64
	Currency    string
}

// Hasil pemrosesan webhook (label metrik/log; nilai webhook_events.result huruf besar).
const (
	ResultProcessed        = "processed"
	ResultDuplicate        = "duplicate"
	ResultUnknownReference = "unknown_reference"
	ResultMismatch         = "mismatch"
	ResultPaidLate         = "paid_late"
	ResultIgnored          = "ignored"
)

var eventResult = map[string]string{
	ResultProcessed: "PROCESSED", ResultUnknownReference: "UNKNOWN_REFERENCE", ResultMismatch: "MISMATCH",
	ResultPaidLate: "PAID_LATE", ResultIgnored: "IGNORED",
}

// Outcome adalah hasil satu webhook untuk log dan metrik (tanpa provider_ref, body, atau data pribadi).
type Outcome struct {
	Result    string
	Reason    string
	PaymentID string
}

// ErrInvalidEvent: body webhook tidak sesuai kontrak (400).
var ErrInvalidEvent = errors.New("body webhook tidak sesuai kontrak")

type eventJSON struct {
	EventID     *string `json:"event_id"`
	ProviderRef *string `json:"provider_ref"`
	Status      *string `json:"status"`
	Amount      *int64  `json:"amount"`
	Currency    *string `json:"currency"`
}

// eventKeys adalah nama field kontrak, persis (huruf kecil).
var eventKeys = map[string]bool{"event_id": true, "provider_ref": true, "status": true, "amount": true, "currency": true}

// ParseEvent memvalidasi body (sudah diverifikasi tanda tangannya): tepat satu objek, hanya field kontrak dengan
// ejaan persis dan tanpa duplikat (encoding/json tidak peka huruf dan memakai key terakhir; review security T3),
// semua field wajib, batas panjang, enum, dan tanpa karakter kontrol (NUL ditolak PostgreSQL → dulu 500).
func ParseEvent(body []byte) (Event, error) {
	if !exactKeys(body) {
		return Event{}, ErrInvalidEvent
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	var in eventJSON
	if err := dec.Decode(&in); err != nil {
		return Event{}, ErrInvalidEvent
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return Event{}, ErrInvalidEvent
	}
	if in.EventID == nil || in.ProviderRef == nil || in.Status == nil || in.Amount == nil || in.Currency == nil {
		return Event{}, ErrInvalidEvent
	}
	ev := Event{EventID: *in.EventID, ProviderRef: *in.ProviderRef, Status: *in.Status, Amount: *in.Amount, Currency: *in.Currency}
	if !ev.valid() {
		return Event{}, ErrInvalidEvent
	}
	return ev, nil
}

func (ev Event) valid() bool {
	return between(len(ev.EventID), 1, 100) && between(len(ev.ProviderRef), 1, 100) &&
		(ev.Status == StatusPaid || ev.Status == StatusFailed) && ev.Amount >= 0 && len(ev.Currency) == 3 &&
		printable(ev.EventID) && printable(ev.ProviderRef) && printable(ev.Currency)
}

// printable: tanpa karakter kontrol ASCII (termasuk NUL dan baris baru).
func printable(s string) bool {
	for _, c := range []byte(s) {
		if c < 0x20 || c == 0x7f {
			return false
		}
	}
	return true
}

// exactKeys memeriksa key tingkat atas: objek JSON, setiap key ada di kontrak dengan ejaan persis, tanpa duplikat.
// Nilai divalidasi kemudian oleh ParseEvent.
func exactKeys(body []byte) bool {
	dec := json.NewDecoder(bytes.NewReader(body))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return false
	}
	seen := make(map[string]bool, len(eventKeys))
	for dec.More() {
		tok, err := dec.Token()
		key, ok := tok.(string)
		if err != nil || !ok || !eventKeys[key] || seen[key] {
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

func between(n, lo, hi int) bool { return n >= lo && n <= hi }

// Webhook memproses event tepat sekali per event_id (REQ-003-3..5, AC-003-4..9) dalam satu transaksi:
// catat event (duplikat → selesai) → cari pembayaran tanpa kunci → kunci order FOR NO KEY UPDATE → kunci
// pembayaran FOR UPDATE → keputusan (plan 003 LLD) → stok berurutan bila PAID. Urutan kunci order → pembayaran →
// stok sama dengan mulai bayar dan job kedaluwarsa. Gagal (mis. lock_timeout) = event tidak tercatat, sehingga
// pengiriman ulang penyedia diproses normal.
func (s *Service) Webhook(ctx context.Context, ev Event) (Outcome, error) {
	var out Outcome
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL lock_timeout = '500ms'"); err != nil {
			return fmt.Errorf("lock_timeout: %w", err)
		}
		// Event bersamaan dengan event_id sama menunggu di primary key sampai yang pertama selesai, lalu DO NOTHING.
		tag, err := tx.Exec(ctx, `INSERT INTO webhook_events (event_id, provider_ref, event_status, amount, currency, result)
			VALUES ($1, $2, $3, $4, $5, 'IGNORED') ON CONFLICT DO NOTHING`, ev.EventID, ev.ProviderRef, ev.Status, ev.Amount, ev.Currency)
		if err != nil {
			return fmt.Errorf("catat webhook: %w", err)
		}
		if tag.RowsAffected() == 0 {
			out = Outcome{Result: ResultDuplicate, Reason: "event_id sudah diproses"}
			return nil
		}
		if out, err = apply(ctx, tx, ev); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE webhook_events SET result = $2, reason = $3 WHERE event_id = $1",
			ev.EventID, eventResult[out.Result], out.Reason); err != nil {
			return fmt.Errorf("simpan hasil webhook: %w", err)
		}
		return nil
	})
	if err != nil {
		return Outcome{}, mapDBError(err)
	}
	return out, nil
}

// locked adalah keadaan pembayaran dan order di bawah kunci.
type locked struct {
	PaymentID, OrderID     string
	OrderStatus, PayStatus string
	Amount                 int64
	Currency               string
}

// decision adalah hasil tabel keputusan: status pembayaran berikutnya ("" = tidak berubah) dan apakah order
// menjadi PAID.
type decision struct {
	Next, Result, Reason string
	MarkOrderPaid        bool
}

// decide adalah tabel keputusan webhook (plan 003 LLD, AC-003-4..8, TC-003-15) tanpa I/O.
func decide(st locked, ev Event) decision {
	switch {
	case st.PayStatus == StatusExpired && ev.Status == StatusPaid:
		// Job sudah mengedaluwarsakan order; uang sudah diterima → refund manual (G1, AC-003-8).
		return decision{Next: StatusPaidLate, Result: ResultPaidLate, Reason: "pembayaran sudah kedaluwarsa; refund manual"}
	case st.PayStatus != StatusPending:
		return decision{Result: ResultIgnored, Reason: "pembayaran sudah final (" + st.PayStatus + ")"}
	case ev.Status == StatusFailed:
		return decision{Next: StatusFailed, Result: ResultProcessed, Reason: "pembayaran gagal di penyedia"}
	case ev.Amount != st.Amount || ev.Currency != st.Currency:
		return decision{Next: StatusMismatch, Result: ResultMismatch, Reason: "jumlah atau mata uang tidak cocok; tindak lanjut CS"}
	case st.OrderStatus != "PENDING_PAYMENT":
		return decision{Next: StatusPaidLate, Result: ResultPaidLate, Reason: "order " + st.OrderStatus + "; refund manual"}
	default:
		return decision{Next: StatusPaid, Result: ResultProcessed, Reason: "pembayaran diterima", MarkOrderPaid: true}
	}
}

// apply mengunci order lalu pembayaran, menjalankan tabel keputusan, dan menerapkannya.
func apply(ctx context.Context, tx pgx.Tx, ev Event) (Outcome, error) {
	st, found, err := lockPayment(ctx, tx, ev.ProviderRef)
	if err != nil {
		return Outcome{}, err
	}
	if !found {
		return Outcome{Result: ResultUnknownReference, Reason: "provider_ref tidak dikenal"}, nil
	}
	d := decide(st, ev)
	if d.MarkOrderPaid {
		if err := markOrderPaid(ctx, tx, st.OrderID); err != nil {
			return Outcome{}, err
		}
	}
	if d.Next != "" {
		if _, err := tx.Exec(ctx, "UPDATE payments SET status = $2, updated_at = now() WHERE id = $1::uuid", st.PaymentID, d.Next); err != nil {
			return Outcome{}, fmt.Errorf("ubah status pembayaran: %w", err)
		}
	}
	return Outcome{Result: d.Result, Reason: d.Reason, PaymentID: st.PaymentID}, nil
}

// lockPayment mencari pembayaran tanpa kunci, lalu mengunci order (FOR NO KEY UPDATE) dan pembayaran (FOR UPDATE)
// dengan urutan kunci order → pembayaran.
func lockPayment(ctx context.Context, tx pgx.Tx, ref string) (locked, bool, error) {
	var st locked
	err := tx.QueryRow(ctx, "SELECT id::text, order_id::text FROM payments WHERE provider_ref = $1", ref).Scan(&st.PaymentID, &st.OrderID)
	if errors.Is(err, pgx.ErrNoRows) {
		return locked{}, false, nil
	}
	if err != nil {
		return locked{}, false, fmt.Errorf("cari pembayaran: %w", err)
	}
	if err := tx.QueryRow(ctx, "SELECT status FROM orders WHERE id = $1::uuid FOR NO KEY UPDATE", st.OrderID).Scan(&st.OrderStatus); err != nil {
		return locked{}, false, fmt.Errorf("kunci order: %w", err)
	}
	if err := tx.QueryRow(ctx, "SELECT status, amount, currency FROM payments WHERE id = $1::uuid FOR UPDATE", st.PaymentID).
		Scan(&st.PayStatus, &st.Amount, &st.Currency); err != nil {
		return locked{}, false, fmt.Errorf("kunci pembayaran: %w", err)
	}
	return st, true, nil
}

// markOrderPaid: stok terpesan menjadi terjual (kunci berurutan, ADR 0002), order PAID, riwayat 'payment'.
func markOrderPaid(ctx context.Context, tx pgx.Tx, orderID string) error {
	rows, err := tx.Query(ctx, "SELECT product_id::text, quantity FROM order_items WHERE order_id = $1::uuid ORDER BY product_id", orderID)
	if err != nil {
		return fmt.Errorf("baca item order: %w", err)
	}
	lines, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (stock.Line, error) {
		var l stock.Line
		err := row.Scan(&l.ProductID, &l.Quantity)
		return l, err
	})
	if err != nil {
		return fmt.Errorf("baca item order: %w", err)
	}
	pids := make([]string, len(lines))
	for i, l := range lines {
		pids[i] = l.ProductID
	}
	if _, err := stock.LockOrdered(ctx, tx, pids); err != nil {
		return err
	}
	if err := stock.Sell(ctx, tx, lines); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "UPDATE orders SET status = 'PAID' WHERE id = $1::uuid", orderID); err != nil {
		return fmt.Errorf("order PAID: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO order_status_history (order_id, from_status, to_status, reason)
		VALUES ($1::uuid, 'PENDING_PAYMENT', 'PAID', 'payment')`, orderID); err != nil {
		return fmt.Errorf("riwayat status: %w", err)
	}
	return nil
}
