package payment_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yswijaya0106/pilot-project/internal/payment"
	"github.com/yswijaya0106/pilot-project/internal/platform/logging"
)

// webhookSecret sintetis untuk test (repo publik; bukan rahasia nyata).
const webhookSecret = "rahasia-webhook-uji-sintetis-0123456789"

type event struct {
	EventID     string `json:"event_id"`
	ProviderRef string `json:"provider_ref"`
	Status      string `json:"status"`
	Amount      int64  `json:"amount"`
	Currency    string `json:"currency"`
}

// hook mengirim webhook bertanda tangan benar (atau dengan sig pengganti bila sig != "").
func (e env) hook(body []byte, sig string, ctx context.Context) *httptest.ResponseRecorder {
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	if sig == "" {
		sig = payment.Sign(webhookSecret, ts, body)
	}
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "http://example.test/v1/webhooks/fakepay", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Fakepay-Timestamp", ts)
	req.Header.Set("X-Fakepay-Signature", sig)
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, req)
	return rec
}

func (e env) send(t *testing.T, ev event) *httptest.ResponseRecorder {
	t.Helper()
	b, err := json.Marshal(ev)
	if err != nil {
		t.Fatal(err)
	}
	return e.hook(b, "", context.Background())
}

// pending membuat order (qty × A seharga price) dengan pembayaran PENDING; mengembalikan order dan provider_ref.
func (e env) pending(t *testing.T, sku string, price int64, qty int) (placed, string) {
	t.Helper()
	p := e.placeOrder(t, sku, price, qty)
	rec := e.start(p, "pay-"+sku+"-0001")
	if rec.Code != 201 {
		t.Fatalf("mulai bayar: %d %s", rec.Code, rec.Body.String())
	}
	var pj paymentJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &pj); err != nil {
		t.Fatal(err)
	}
	return p, pj.ProviderRef
}

// snapshot adalah keadaan yang tidak boleh berubah oleh webhook yang ditolak/diabaikan.
type snapshot struct {
	OrderStatus, PaymentStatus string
	OnHand, Reserved, Events   int
	History                    int
}

func (e env) snap(t *testing.T, p placed, ref string) snapshot {
	t.Helper()
	var s snapshot
	err := e.pool.QueryRow(context.Background(), `SELECT o.status, coalesce((SELECT status FROM payments WHERE provider_ref = $2), ''),
		s.on_hand, s.reserved, (SELECT count(*) FROM webhook_events), (SELECT count(*) FROM order_status_history WHERE order_id = o.id)
		FROM orders o, stock s WHERE o.id = $1 AND s.product_id = $3`, p.OrderID, ref, p.ProductID).
		Scan(&s.OrderStatus, &s.PaymentStatus, &s.OnHand, &s.Reserved, &s.Events, &s.History)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (e env) eventResult(t *testing.T, id string) string {
	t.Helper()
	var r string
	if err := e.pool.QueryRow(context.Background(), "SELECT result FROM webhook_events WHERE event_id = $1", id).Scan(&r); err != nil {
		t.Fatalf("webhook_events %s: %v", id, err)
	}
	return r
}

func ok200(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"received":true}` {
		t.Fatalf("respons = %d %s", rec.Code, rec.Body.String())
	}
}

// TC-003-8 (AC-003-3): tanda tangan salah → 401, tidak ada perubahan apa pun (termasuk webhook_events).
func TestTC003_8_InvalidWebhookChangesNothing(t *testing.T) {
	e := newEnv(t)
	p, ref := e.pending(t, "A", 150000, 2)
	before := e.snap(t, p, ref)
	b, _ := json.Marshal(event{"evt-1", ref, "PAID", 300000, "IDR"})
	for name, sig := range map[string]string{"salah": strings.Repeat("0", 64), "rahasia lain": payment.Sign("rahasia-lain-0123456789-0123456789-xx", strconv.FormatInt(time.Now().Unix(), 10), b)} {
		rec := e.hook(b, sig, context.Background())
		if rec.Code != http.StatusUnauthorized || errCode(t, rec) != "INVALID_SIGNATURE" {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	req := httptest.NewRequest(http.MethodPost, "http://example.test/v1/webhooks/fakepay", bytes.NewReader(b))
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, req) // tanpa header sama sekali
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("tanpa header: %d %s", rec.Code, rec.Body.String())
	}
	if after := e.snap(t, p, ref); after != before {
		t.Fatalf("keadaan berubah: %+v → %+v", before, after)
	}
}

// TC-003-9 (AC-003-4): PAID valid → pembayaran & order PAID, stok terjual, riwayat 'payment'.
func TestTC003_9_PaidWebhook(t *testing.T) {
	e := newEnv(t)
	p, ref := e.pending(t, "A", 150000, 2)
	before := e.snap(t, p, ref)
	ok200(t, e.send(t, event{"evt-1", ref, "PAID", 300000, "IDR"}))
	after := e.snap(t, p, ref)
	if after.OrderStatus != "PAID" || after.PaymentStatus != "PAID" {
		t.Fatalf("status = %+v", after)
	}
	if after.OnHand != before.OnHand-2 || after.Reserved != before.Reserved-2 {
		t.Fatalf("stok %+v → %+v", before, after)
	}
	if n := e.count(t, `SELECT count(*) FROM order_status_history WHERE order_id = $1 AND from_status = 'PENDING_PAYMENT' AND to_status = 'PAID' AND reason = 'payment'`, p.OrderID); n != 1 {
		t.Fatalf("riwayat PAID = %d", n)
	}
	if r := e.eventResult(t, "evt-1"); r != "PROCESSED" {
		t.Fatalf("result = %s", r)
	}
}

// TC-003-10 (AC-003-5): jumlah atau mata uang beda → MISMATCH, order & stok tidak berubah.
func TestTC003_10_AmountOrCurrencyMismatch(t *testing.T) {
	e := newEnv(t)
	for i, ev := range []event{{Amount: 299999, Currency: "IDR"}, {Amount: 300000, Currency: "USD"}} {
		p, ref := e.pending(t, fmt.Sprintf("M%d", i), 150000, 2)
		before := e.snap(t, p, ref)
		ev.EventID, ev.ProviderRef, ev.Status = fmt.Sprintf("evt-m%d", i), ref, "PAID"
		ok200(t, e.send(t, ev))
		after := e.snap(t, p, ref)
		if after.PaymentStatus != "MISMATCH" || after.OrderStatus != "PENDING_PAYMENT" || after.OnHand != before.OnHand || after.Reserved != before.Reserved {
			t.Errorf("%+v: %+v → %+v", ev, before, after)
		}
		if r := e.eventResult(t, ev.EventID); r != "MISMATCH" {
			t.Errorf("result = %s", r)
		}
		// Review security T3 temuan 2: jumlah & mata uang yang benar-benar dibayar tercatat untuk CS (refund).
		var amt int64
		var cur string
		if err := e.pool.QueryRow(context.Background(), "SELECT amount, currency FROM webhook_events WHERE event_id = $1", ev.EventID).Scan(&amt, &cur); err != nil || amt != ev.Amount || cur != ev.Currency {
			t.Errorf("webhook_events amount/currency = %d %s (%v), ingin %d %s", amt, cur, err, ev.Amount, ev.Currency)
		}
	}
}

// TC-003-11 (AC-003-6): FAILED → pembayaran FAILED, order tetap; pembayaran baru boleh.
func TestTC003_11_FailedThenPayAgain(t *testing.T) {
	e := newEnv(t)
	p, ref := e.pending(t, "A", 1000, 1)
	before := e.snap(t, p, ref)
	ok200(t, e.send(t, event{"evt-f", ref, "FAILED", 1000, "IDR"}))
	after := e.snap(t, p, ref)
	if after.PaymentStatus != "FAILED" || after.OrderStatus != "PENDING_PAYMENT" || after.Reserved != before.Reserved {
		t.Fatalf("%+v → %+v", before, after)
	}
	if rec := e.start(p, "pay-key-baru-01"); rec.Code != 201 {
		t.Fatalf("pembayaran baru: %d %s", rec.Code, rec.Body.String())
	}
}

// TC-003-12 (AC-003-7): event sama berurutan dan 10× bersamaan → semua 200, efek tepat sekali, 1 baris event.
func TestTC003_12_DuplicateEvents(t *testing.T) {
	e := newEnv(t)
	p, ref := e.pending(t, "A", 1000, 2)
	before := e.snap(t, p, ref)
	ev := event{"evt-dup", ref, "PAID", 2000, "IDR"}
	ok200(t, e.send(t, ev))
	ok200(t, e.send(t, ev))

	q, ref2 := e.pending(t, "B", 1000, 2)
	before2 := e.snap(t, q, ref2)
	ev2 := event{"evt-dup-conc", ref2, "PAID", 2000, "IDR"}
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if rec := e.send(t, ev2); rec.Code != 200 {
				t.Errorf("bersamaan: %d %s", rec.Code, rec.Body.String())
			}
		}()
	}
	wg.Wait()
	for _, c := range []struct {
		p      placed
		ref    string
		before snapshot
	}{{p, ref, before}, {q, ref2, before2}} {
		after := e.snap(t, c.p, c.ref)
		if after.OnHand != c.before.OnHand-2 || after.Reserved != c.before.Reserved-2 || after.OrderStatus != "PAID" {
			t.Errorf("stok/status %+v → %+v", c.before, after)
		}
	}
	if n := e.count(t, "SELECT count(*) FROM webhook_events WHERE event_id IN ('evt-dup', 'evt-dup-conc')"); n != 2 {
		t.Fatalf("baris webhook_events = %d", n)
	}
	for _, id := range []string{"evt-dup", "evt-dup-conc"} { // duplikat tidak menimpa hasil event pertama
		if r := e.eventResult(t, id); r != "PROCESSED" {
			t.Errorf("%s result = %s", id, r)
		}
	}
}

// TC-003-13 (AC-003-8): order & pembayaran sudah EXPIRED (oleh job) → PAID terlambat = PAID_LATE, stok tetap.
func TestTC003_13_PaidLate(t *testing.T) {
	e := newEnv(t)
	p, ref := e.pending(t, "A", 1000, 2)
	ctx := context.Background()
	// Simulasi hasil job kedaluwarsa (T4): order EXPIRED, pembayaran EXPIRED, reserved dilepas.
	for _, q := range []string{
		"UPDATE orders SET status = 'EXPIRED' WHERE id = '" + p.OrderID + "'",
		"UPDATE payments SET status = 'EXPIRED' WHERE provider_ref = '" + ref + "'",
		"UPDATE stock SET reserved = reserved - 2 WHERE product_id = '" + p.ProductID + "'",
	} {
		if _, err := e.pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	before := e.snap(t, p, ref)
	ok200(t, e.send(t, event{"evt-late", ref, "PAID", 2000, "IDR"}))
	after := e.snap(t, p, ref)
	if after.PaymentStatus != "PAID_LATE" || after.OrderStatus != "EXPIRED" || after.OnHand != before.OnHand || after.Reserved != before.Reserved || after.History != before.History {
		t.Fatalf("%+v → %+v", before, after)
	}
	if r := e.eventResult(t, "evt-late"); r != "PAID_LATE" {
		t.Fatalf("result = %s", r)
	}
}

// TC-003-14 (AC-003-9): provider_ref tidak dikenal → 200, UNKNOWN_REFERENCE, tidak ada perubahan lain.
func TestTC003_14_UnknownReference(t *testing.T) {
	e := newEnv(t)
	p, ref := e.pending(t, "A", 1000, 1)
	before := e.snap(t, p, ref)
	ok200(t, e.send(t, event{"evt-unk", "fp_AAAAAAAAAAAAAAAAAAAAAA", "PAID", 1000, "IDR"}))
	after := e.snap(t, p, ref)
	before.Events++
	if after != before {
		t.Fatalf("%+v → %+v", before, after)
	}
	if r := e.eventResult(t, "evt-unk"); r != "UNKNOWN_REFERENCE" {
		t.Fatalf("result = %s", r)
	}
}

// TC-003-15: event baru untuk pembayaran yang sudah final → IGNORED, pembayaran tetap.
func TestTC003_15_FinalPaymentIgnored(t *testing.T) {
	e := newEnv(t)
	p, ref := e.pending(t, "A", 1000, 1)
	ok200(t, e.send(t, event{"evt-paid", ref, "PAID", 1000, "IDR"}))
	before := e.snap(t, p, ref)
	ok200(t, e.send(t, event{"evt-fail-late", ref, "FAILED", 1000, "IDR"}))
	ok200(t, e.send(t, event{"evt-paid-again", ref, "PAID", 1000, "IDR"}))
	after := e.snap(t, p, ref)
	before.Events += 2
	if after != before {
		t.Fatalf("%+v → %+v", before, after)
	}
	for _, id := range []string{"evt-fail-late", "evt-paid-again"} {
		if r := e.eventResult(t, id); r != "IGNORED" {
			t.Errorf("%s result = %s", id, r)
		}
	}
}

// TC-003-19 (AC-003-12): satu baris log per webhook (event_id, hasil, alasan); tanpa rahasia, tanda tangan,
// body mentah, atau provider_ref.
func TestTC003_19_WebhookLogsAreClean(t *testing.T) {
	e := newEnv(t)
	_, ref := e.pending(t, "A", 1000, 1)
	var buf bytes.Buffer
	log, err := logging.New(&buf, "info", "pilot-order", "test", "test")
	if err != nil {
		t.Fatal(err)
	}
	ctx := logging.WithLogger(context.Background(), log)
	valid, _ := json.Marshal(event{"evt-log-1", ref, "PAID", 1000, "IDR"})
	unknown, _ := json.Marshal(event{"evt-log-2", "fp_BBBBBBBBBBBBBBBBBBBBBB", "PAID", 1000, "IDR"})
	badSig := strings.Repeat("a", 64)
	recs := []*httptest.ResponseRecorder{
		e.hook(valid, "", ctx), e.hook(valid, "", ctx), e.hook(valid, badSig, ctx), e.hook(unknown, "", ctx),
	}
	checkWebhookLog(t, buf.String(), []string{"processed", "duplicate", "invalid_signature", "unknown_reference"})
	for _, leak := range []string{webhookSecret, badSig, string(valid), ref, "fp_BBBB"} {
		if strings.Contains(buf.String(), leak) {
			t.Errorf("log memuat %q", leak)
		}
	}
	for _, r := range recs[:2] {
		ok200(t, r)
	}
}

// TC-003-23: body > 16 KB, field tak dikenal, status di luar enum (bertanda tangan valid) → 400, tanpa perubahan.
func TestTC003_23_InvalidWebhookBody(t *testing.T) {
	e := newEnv(t)
	p, ref := e.pending(t, "A", 1000, 1)
	before := e.snap(t, p, ref)
	big := []byte(`{"event_id":"evt-big","provider_ref":"` + ref + `","status":"PAID","amount":1000,"currency":"IDR","x":"` + strings.Repeat("a", 17*1024) + `"}`)
	bodies := map[string][]byte{
		"17 KB":             big,
		"field tak dikenal": []byte(`{"event_id":"evt-x","provider_ref":"` + ref + `","status":"PAID","amount":1000,"currency":"IDR","extra":1}`),
		"status REFUNDED":   []byte(`{"event_id":"evt-r","provider_ref":"` + ref + `","status":"REFUNDED","amount":1000,"currency":"IDR"}`),
		"field kurang":      []byte(`{"event_id":"evt-k","provider_ref":"` + ref + `","status":"PAID","amount":1000}`),
		"amount negatif":    []byte(`{"event_id":"evt-n","provider_ref":"` + ref + `","status":"PAID","amount":-1,"currency":"IDR"}`),
		"event_id kosong":   []byte(`{"event_id":"","provider_ref":"` + ref + `","status":"PAID","amount":1000,"currency":"IDR"}`),
		"bukan JSON":        []byte(`bukan json`),
		"dua objek":         []byte(`{"event_id":"a","provider_ref":"b","status":"PAID","amount":1,"currency":"IDR"}{}`),
		// Review security T3 temuan 1: NUL ditolak PostgreSQL (22021) → dulu 500 permanen; karakter kontrol → 400.
		"event_id NUL":     []byte(`{"event_id":"evt-\u0000x","provider_ref":"` + ref + `","status":"PAID","amount":1000,"currency":"IDR"}`),
		"provider_ref NUL": []byte(`{"event_id":"evt-y","provider_ref":"fp_\u0000","status":"PAID","amount":1000,"currency":"IDR"}`),
		"currency kontrol": []byte(`{"event_id":"evt-z","provider_ref":"` + ref + `","status":"PAID","amount":1000,"currency":"ID\n"}`),
		// Saran 1: key duplikat / huruf beda tidak boleh diterima (additionalProperties: false, parser differential).
		"key huruf besar": []byte(`{"EVENT_ID":"evt-u","provider_ref":"` + ref + `","status":"PAID","amount":1000,"currency":"IDR"}`),
		"key duplikat":    []byte(`{"event_id":"evt-d","provider_ref":"` + ref + `","status":"PAID","amount":1,"amount":1000,"currency":"IDR"}`),
	}
	for name, b := range bodies {
		rec := e.hook(b, "", context.Background())
		if rec.Code != http.StatusBadRequest || errCode(t, rec) != "VALIDATION_ERROR" {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	if after := e.snap(t, p, ref); after != before {
		t.Fatalf("%+v → %+v", before, after)
	}
}

// Order sedang dikunci (mis. job) lebih lama dari lock_timeout → 503 cepat; event tidak tercatat sehingga
// pengiriman ulang penyedia diproses normal.
func TestWebhookLockTimeoutIsRetryable(t *testing.T) {
	e := newEnv(t)
	p, ref := e.pending(t, "A", 1000, 1)
	ctx := context.Background()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "SELECT 1 FROM orders WHERE id = $1 FOR UPDATE", p.OrderID); err != nil {
		t.Fatal(err)
	}
	ev := event{"evt-lock", ref, "PAID", 1000, "IDR"}
	began := time.Now()
	rec := e.send(t, ev)
	elapsed := time.Since(began)
	_ = tx.Rollback(ctx)
	if rec.Code != http.StatusServiceUnavailable || errCode(t, rec) != "UNAVAILABLE" {
		t.Fatalf("saat terkunci: %d %s", rec.Code, rec.Body.String())
	}
	if elapsed >= 900*time.Millisecond {
		t.Fatalf("menunggu %v: lock_timeout 500 ms tidak berlaku", elapsed)
	}
	ok200(t, e.send(t, ev))
	if r := e.eventResult(t, "evt-lock"); r != "PROCESSED" {
		t.Fatalf("result = %s", r)
	}
}

// checkWebhookLog: tepat satu baris "webhook" per permintaan dengan result sesuai urutan, reason, dan event_id.
func checkWebhookLog(t *testing.T, logs string, want []string) {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(logs), "\n")
	if len(lines) != len(want) {
		t.Fatalf("baris log = %d, ingin %d:\n%s", len(lines), len(want), logs)
	}
	for i, l := range lines {
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("log bukan JSON: %s", l)
		}
		if m["msg"] != "webhook" || m["result"] != want[i] || m["reason"] == nil || m["event_id"] == nil {
			t.Errorf("baris %d = %s", i, l)
		}
	}
}

// Urutan kunci order → pembayaran (plan 003): webhook yang tidak mengubah order (FAILED) tetap harus menunggu kunci
// order yang dipegang job kedaluwarsa. Tanpa itu, webhook mengunci pembayaran lebih dulu sementara job memegang
// order dan menunggu pembayaran → urutan terbalik (deadlock) dan FAILED bisa menimpa keputusan job.
func TestWebhookWaitsForOrderLockOnEveryPath(t *testing.T) {
	e := newEnv(t)
	p, ref := e.pending(t, "A", 1000, 1)
	ctx := context.Background()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "SELECT 1 FROM orders WHERE id = $1 FOR UPDATE", p.OrderID); err != nil { // seperti job (ADR 0003)
		t.Fatal(err)
	}
	rec := e.send(t, event{"evt-failed-locked", ref, "FAILED", 1000, "IDR"})
	_ = tx.Rollback(ctx)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("FAILED saat order dikunci: %d %s (tidak menunggu kunci order)", rec.Code, rec.Body.String())
	}
	if s := e.snap(t, p, ref); s.PaymentStatus != "PENDING" || s.Events != 0 {
		t.Fatalf("keadaan berubah saat order dikunci: %+v", s)
	}
}

// Review security T3 temuan 1 & saran 2–4: jalur error tetap tepat satu baris log "webhook" (tanpa "request failed"
// tambahan); 401 tidak mencatat event_id dari body yang belum terverifikasi; parse gagal setelah tanda tangan valid
// berlabel verified=true; jumlah dicatat di log untuk mismatch.
func TestWebhookErrorPathsLogOnce(t *testing.T) {
	e := newEnv(t)
	p, ref := e.pending(t, "A", 1000, 2)
	_, ref2 := e.pending(t, "B", 1000, 1)
	// reserved 0 padahal order memesan 2: Sell melanggar CHECK reserved ≥ 0 → error internal (bukan kunci).
	if _, err := e.pool.Exec(context.Background(), "UPDATE stock SET reserved = 0 WHERE product_id = $1", p.ProductID); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	log, err := logging.New(&buf, "info", "pilot-order", "test", "test")
	if err != nil {
		t.Fatal(err)
	}
	ctx := logging.WithLogger(context.Background(), log)
	failing, _ := json.Marshal(event{"evt-err", ref, "PAID", 2000, "IDR"})
	forged, _ := json.Marshal(event{"evt-palsu-penyerang", ref, "PAID", 2000, "IDR"})
	mismatch, _ := json.Marshal(event{"evt-mm", ref2, "PAID", 777, "IDR"})
	r1 := e.hook(failing, "", ctx)
	r2 := e.hook(forged, strings.Repeat("b", 64), ctx)
	r3 := e.hook([]byte(`{"event_id":"evt-parse"}`), "", ctx)
	r4 := e.hook(mismatch, "", ctx)
	if r1.Code != http.StatusInternalServerError || r2.Code != 401 || r3.Code != 400 || r4.Code != 200 {
		t.Fatalf("status = %d %d %d %d", r1.Code, r2.Code, r3.Code, r4.Code)
	}
	checkWebhookLog(t, buf.String(), []string{"error", "invalid_signature", "invalid", "mismatch"})
	checkErrorPathFields(t, strings.Split(strings.TrimSpace(buf.String()), "\n"))
}

// checkErrorPathFields: 401 tanpa event_id palsu, verified benar per jalur, jumlah dibayar di log mismatch.
func checkErrorPathFields(t *testing.T, lines []string) {
	t.Helper()
	var m [4]map[string]any
	for i := range m {
		_ = json.Unmarshal([]byte(lines[i]), &m[i])
	}
	if strings.Contains(lines[1], "evt-palsu-penyerang") {
		t.Errorf("event_id belum terverifikasi masuk log: %s", lines[1])
	}
	if m[2]["verified"] != true || m[1]["verified"] != false {
		t.Errorf("label verified salah: %s / %s", lines[1], lines[2])
	}
	if m[3]["amount"] != float64(777) || m[3]["currency"] != "IDR" {
		t.Errorf("log mismatch tanpa jumlah dibayar: %s", lines[3])
	}
}

// Keputusan PO 2026-12-04 (di sesi, review security T3 saran 5): PAID untuk order yang sudah lewat expires_at tetapi
// belum dikedaluwarsakan job (status masih PENDING_PAYMENT, stok masih terpesan) diterima sebagai PAID.
func TestPaidAfterExpiresAtBeforeJobIsAccepted(t *testing.T) {
	e := newEnv(t)
	p, ref := e.pending(t, "A", 1000, 2)
	if _, err := e.pool.Exec(context.Background(), "UPDATE orders SET expires_at = now() - interval '1 minute' WHERE id = $1", p.OrderID); err != nil {
		t.Fatal(err)
	}
	before := e.snap(t, p, ref)
	ok200(t, e.send(t, event{"evt-tepat-batas", ref, "PAID", 2000, "IDR"}))
	after := e.snap(t, p, ref)
	if after.OrderStatus != "PAID" || after.PaymentStatus != "PAID" || after.OnHand != before.OnHand-2 || after.Reserved != before.Reserved-2 {
		t.Fatalf("%+v → %+v", before, after)
	}
}
