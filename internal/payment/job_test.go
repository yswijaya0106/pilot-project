package payment_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/yswijaya0106/pilot-project/internal/payment"
	"github.com/yswijaya0106/pilot-project/internal/platform/logging"
)

type fakeExpirer struct {
	calls atomic.Int32
	err   error
}

func (f *fakeExpirer) ExpireOnce(context.Context) (payment.ExpiryStats, error) {
	f.calls.Add(1)
	return payment.ExpiryStats{Expired: 2, KeysDeleted: 1,
		Skipped: []payment.Skip{{OrderID: "11111111-1111-1111-1111-111111111111", Reason: "stock_busy"}}}, f.err
}

// Job berjalan tiap interval, mencatat metrik, dan berhenti saat context dibatalkan (ADR 0003).
func TestJobRunsPeriodicallyAndStops(t *testing.T) {
	f := &fakeExpirer{}
	reg := prometheus.NewRegistry()
	var buf bytes.Buffer
	log, _ := logging.New(&buf, "info", "pilot-order", "test", "test")
	ctx, cancel := context.WithCancel(logging.WithLogger(context.Background(), log))
	j := payment.NewJob(f, 10*time.Millisecond, reg)
	done := make(chan struct{})
	go func() { j.Run(ctx); close(done) }()
	deadline := time.Now().Add(2 * time.Second)
	for f.calls.Load() < 3 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("job tidak berhenti setelah context dibatalkan")
	}
	n := f.calls.Load()
	if n < 3 {
		t.Fatalf("job dipanggil %d kali", n)
	}
	time.Sleep(30 * time.Millisecond)
	if f.calls.Load() != n {
		t.Fatal("job masih berjalan setelah berhenti")
	}
	if got := testutil.ToFloat64(j.Expired()); got != float64(2*n) {
		t.Fatalf("order_expired_total = %v, ingin %d", got, 2*n)
	}
	if !strings.Contains(buf.String(), `"msg":"expiry job"`) {
		t.Fatalf("log putaran tidak ada: %s", buf.String())
	}
}

// Error satu putaran dicatat (warn) dan job tetap berjalan; putaran berikutnya dicoba lagi.
func TestJobSurvivesErrors(t *testing.T) {
	f := &fakeExpirer{err: errors.New("db sibuk")}
	var buf bytes.Buffer
	log, _ := logging.New(&buf, "info", "pilot-order", "test", "test")
	ctx, cancel := context.WithCancel(logging.WithLogger(context.Background(), log))
	j := payment.NewJob(f, 5*time.Millisecond, prometheus.NewRegistry())
	done := make(chan struct{})
	go func() { j.Run(ctx); close(done) }()
	deadline := time.Now().Add(2 * time.Second)
	for f.calls.Load() < 3 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-done // buf hanya dibaca setelah job berhenti menulis (data race di -race)
	if f.calls.Load() < 3 || !strings.Contains(buf.String(), `"msg":"expiry job failed"`) {
		t.Fatalf("calls %d, log %s", f.calls.Load(), buf.String())
	}
}

// Review security T4 temuan 2: order yang dilewati dan putaran gagal terlihat di metrik (untuk alert) dan log.
func TestJobReportsSkipsAndErrors(t *testing.T) {
	f := &fakeExpirer{err: errors.New("db sibuk")}
	reg := prometheus.NewRegistry()
	var buf bytes.Buffer
	log, _ := logging.New(&buf, "info", "pilot-order", "test", "test")
	ctx, cancel := context.WithCancel(logging.WithLogger(context.Background(), log))
	j := payment.NewJob(f, 5*time.Millisecond, reg)
	done := make(chan struct{})
	go func() { j.Run(ctx); close(done) }()
	for f.calls.Load() < 2 {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-done
	n := float64(f.calls.Load())
	if got := testutil.ToFloat64(j.Skipped().WithLabelValues("stock_busy")); got != n {
		t.Errorf("expiry_job_skipped_total{stock_busy} = %v, ingin %v", got, n)
	}
	// Putaran yang terpotong shutdown (ctx dibatalkan) sengaja tidak dihitung sebagai error.
	if got := testutil.ToFloat64(j.Errors()); got < n-1 || got > n {
		t.Errorf("expiry_job_errors_total = %v, ingin %v atau %v", got, n-1, n)
	}
	if !strings.Contains(buf.String(), `"msg":"expiry job skipped orders"`) || !strings.Contains(buf.String(), "11111111-1111-1111-1111-111111111111") {
		t.Errorf("log order yang dilewati tidak ada: %s", buf.String())
	}
}
