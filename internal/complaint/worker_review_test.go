package complaint_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/yswijaya0106/pilot-project/internal/complaint"
)

// Review security T3 (004): reproduksi P1–P4, S5, S6, S10.

// P1: shutdown di tengah panggilan → sewa dilepas, percobaan tidak terbuang, tidak dihitung gagal.
func TestReviewP1_ShutdownMidCall(t *testing.T) {
	e := newEnv(t)
	p := e.placeOrder(t, "P-1")
	id := e.newComplaint(t, p, "cmp-sd-0001", msg)
	entered := make(chan struct{}, 1)
	f := newFake(t, func(int, string) (int, string, string) {
		entered <- struct{}{}
		time.Sleep(500 * time.Millisecond)
		return okReply(0.9, "x")(0, "")
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _, _ = e.worker(t, f, nil).RunOnce(ctx); close(done) }()
	waitOrFail(t, entered, "tidak memanggil model")
	cancel()
	waitOrFail(t, done, "worker tidak berhenti")
	if n := e.count(t, "SELECT count(*) FROM complaints WHERE id = $1 AND status = 'RECEIVED' AND lease_token IS NULL AND lease_until IS NULL AND attempts = 0", id); n != 1 {
		status, _, _, _, attempts := e.complaintRow(t, id)
		t.Fatalf("setelah shutdown: %s attempts %d (sewa harus lepas, percobaan dikembalikan)", status, attempts)
	}
}

// P2: klaim per gelombang — tidak pernah ada lebih dari Parallel keluhan yang bersewa (sewa 60 s cukup untuk
// satu panggilan 20 s, bukan 3 gelombang).
func TestReviewP2_ClaimPerWave(t *testing.T) {
	e := newEnv(t)
	for i := range 10 {
		pp := e.placeOrder(t, fmt.Sprintf("P-%d", i))
		e.newComplaint(t, pp, fmt.Sprintf("cmp-wv-%04d", i), fmt.Sprintf("keluhan nomor %d tentang paket", i))
	}
	var maxLeased atomic.Int32
	f := newFake(t, func(int, string) (int, string, string) {
		n := int32(e.count(t, "SELECT count(*) FROM complaints WHERE lease_token IS NOT NULL"))
		for {
			m := maxLeased.Load()
			if n <= m || maxLeased.CompareAndSwap(m, n) {
				break
			}
		}
		return okReply(0.9, "x")(0, "")
	})
	opts := complaint.WorkerOptions{Interval: time.Hour, Batch: 10, Parallel: 2, RatePerMinute: 600}
	w := complaint.NewWorker(e.pool, complaint.NewDeepSeek(f.srv.URL, testKey, time.Second), prometheus.NewRegistry(), opts)
	if st, err := w.RunOnce(context.Background()); err != nil || st.Classified != 10 {
		t.Fatalf("RunOnce = %+v, %v", st, err)
	}
	if m := maxLeased.Load(); m > 2 {
		t.Fatalf("keluhan bersewa sekaligus = %d, ingin ≤ Parallel (2)", m)
	}
}

// P4: kelas error penyedia di log dan metrik (401 = kunci bermasalah), tanpa kunci.
func TestReviewP4_ErrorClassLogged(t *testing.T) {
	e := newEnv(t)
	p := e.placeOrder(t, "P-1")
	e.newComplaint(t, p, "cmp-ec-0001", msg)
	f := newFake(t, func(int, string) (int, string, string) { return 401, "", "" })
	var buf bytes.Buffer
	if _, err := e.worker(t, f, &buf).RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	lines := logLines(buf.String(), "complaint classified")
	if len(lines) != 1 || lines[0]["error_class"] != "http_4xx" {
		t.Fatalf("error_class tidak dicatat: %s", buf.String())
	}
	if strings.Contains(buf.String(), testKey) {
		t.Fatal("kunci di log")
	}
}

// S6: biaya/token tercatat walau sewa hilang (panggilan sudah dibayar).
func TestReviewS6_CostRecordedOnLeaseLost(t *testing.T) {
	e := newEnv(t)
	p := e.placeOrder(t, "P-1")
	id := e.newComplaint(t, p, "cmp-cost-0001", msg)
	f := newFake(t, func(int, string) (int, string, string) {
		_, _ = e.pool.Exec(context.Background(), "UPDATE complaints SET lease_token = gen_random_uuid() WHERE id = $1", id) // sewa diambil alih
		return okReply(0.9, "x")(0, "")
	})
	reg := prometheus.NewRegistry()
	opts := complaint.WorkerOptions{Interval: time.Hour, Batch: 10, Parallel: 1, RatePerMinute: 600}
	w := complaint.NewWorker(e.pool, complaint.NewDeepSeek(f.srv.URL, testKey, time.Second), reg, opts)
	if st, err := w.RunOnce(context.Background()); err != nil || st.LeaseLost != 1 {
		t.Fatalf("RunOnce = %+v, %v", st, err)
	}
	mfs, _ := reg.Gather()
	var cost float64
	for _, mf := range mfs {
		if mf.GetName() == "complaint_llm_cost_usd_total" {
			cost = mf.GetMetric()[0].GetCounter().GetValue()
		}
	}
	if cost <= 0 {
		t.Fatal("biaya panggilan yang sewanya hilang tidak tercatat")
	}
}

// S5: keluhan yang sudah diklaim melebihi batas percobaan (mis. worker crash berulang) → triase tanpa memanggil model.
func TestReviewS5_PoisonCapped(t *testing.T) {
	e := newEnv(t)
	p := e.placeOrder(t, "P-1")
	id := e.newComplaint(t, p, "cmp-poison-0001", msg)
	if _, err := e.pool.Exec(context.Background(), "UPDATE complaints SET attempts = 3 WHERE id = $1", id); err != nil {
		t.Fatal(err)
	}
	f := newFake(t, okReply(0.9, "x"))
	if _, err := e.worker(t, f, nil).RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if status, _, reason, _, _ := e.complaintRow(t, id); status != "PERLU_TRIASE" || reason != "PROVIDER_FAILED" || f.calls.Load() != 0 {
		t.Fatalf("%s %s, panggilan %d", status, reason, f.calls.Load())
	}
}

// S10: backoff percobaan ke-2 = 20 s (bukan konstan 10 s).
func TestReviewS10_SecondBackoff20s(t *testing.T) {
	e := newEnv(t)
	p := e.placeOrder(t, "P-1")
	id := e.newComplaint(t, p, "cmp-bo-0001", msg)
	f := newFake(t, func(int, string) (int, string, string) { return 503, "", "" })
	w := e.worker(t, f, nil)
	_, _ = w.RunOnce(context.Background())
	e.dueNow(t)
	_, _ = w.RunOnce(context.Background())
	if n := e.count(t, `SELECT count(*) FROM complaints WHERE id = $1 AND attempts = 2
		AND next_attempt_at BETWEEN now() + interval '18 seconds' AND now() + interval '22 seconds'`, id); n != 1 {
		t.Fatal("backoff percobaan ke-2 bukan ± 20 s")
	}
}

// S10: respons besar dibatasi (64 KiB) dan dihitung gagal sementara, bukan dibaca utuh.
func TestReviewS10_LargeResponseBounded(t *testing.T) {
	big := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"` + strings.Repeat("a", 200<<10) + `"},"finish_reason":"stop"}]}`))
	}))
	defer big.Close()
	_, err := complaint.NewDeepSeek(big.URL, testKey, time.Second).Classify(context.Background(), "teks")
	if err == nil || !complaint.IsTransient(err) {
		t.Fatalf("respons 200 KiB diterima: %v", err)
	}
}
