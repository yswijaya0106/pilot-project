package payment

import (
	"context"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/yswijaya0106/pilot-project/internal/platform/logging"
)

// ExpiryInterval: jarak antar putaran job (ADR 0003, G1).
const ExpiryInterval = 30 * time.Second

// Expirer menjalankan satu putaran job (diimplementasikan Service).
type Expirer interface {
	ExpireOnce(ctx context.Context) (ExpiryStats, error)
}

// Job menjalankan Expirer berkala dalam proses layanan (ADR 0003).
type Job struct {
	exp      Expirer
	interval time.Duration
	expired  prometheus.Counter
	deleted  prometheus.Counter
	skipped  *prometheus.CounterVec
	errors   prometheus.Counter
	duration prometheus.Histogram
}

// NewJob membuat Job dan mendaftarkan metrik order_expired_total, idempotency_keys_deleted_total,
// expiry_job_skipped_total, expiry_job_errors_total, dan expiry_job_duration_seconds ke reg.
func NewJob(exp Expirer, interval time.Duration, reg prometheus.Registerer) *Job {
	j := &Job{
		exp:      exp,
		interval: interval,
		expired:  prometheus.NewCounter(prometheus.CounterOpts{Name: "order_expired_total", Help: "Order yang dikedaluwarsakan job."}),
		deleted:  prometheus.NewCounter(prometheus.CounterOpts{Name: "idempotency_keys_deleted_total", Help: "Respons idempotency > 24 jam yang dihapus."}),
		skipped: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "expiry_job_skipped_total",
			Help: "Order kedaluwarsa yang dilewati per putaran: stock_busy (dicoba lagi), stock_inconsistent (perlu ops)."}, []string{"reason"}),
		errors: prometheus.NewCounter(prometheus.CounterOpts{Name: "expiry_job_errors_total", Help: "Putaran job yang gagal (sebagian atau seluruhnya)."}),
		duration: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name: "expiry_job_duration_seconds", Help: "Durasi satu putaran job kedaluwarsa.",
			Buckets: []float64{0.01, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10},
		}),
	}
	reg.MustRegister(j.expired, j.deleted, j.skipped, j.errors, j.duration)
	return j
}

// Expired mengembalikan counter order_expired_total (untuk test).
func (j *Job) Expired() prometheus.Counter { return j.expired }

// Skipped mengembalikan counter expiry_job_skipped_total (untuk test).
func (j *Job) Skipped() *prometheus.CounterVec { return j.skipped }

// Errors mengembalikan counter expiry_job_errors_total (untuk test).
func (j *Job) Errors() prometheus.Counter { return j.errors }

// Run menjalankan putaran tiap interval sampai ctx dibatalkan, lalu kembali (tidak memulai putaran baru setelah
// pembatalan; putaran yang sedang berjalan selesai atau gagal karena ctx). Error dicatat dan dicoba putaran
// berikutnya.
func (j *Job) Run(ctx context.Context) {
	t := time.NewTicker(j.interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			j.tick(ctx)
		}
	}
}

func (j *Job) tick(ctx context.Context) {
	log := logging.From(ctx)
	began := time.Now()
	st, err := j.exp.ExpireOnce(ctx)
	j.duration.Observe(time.Since(began).Seconds())
	j.expired.Add(float64(st.Expired))
	j.deleted.Add(float64(st.KeysDeleted))
	j.reportSkips(ctx, st.Skipped)
	if err != nil {
		if ctx.Err() == nil {
			j.errors.Inc()
			log.WarnContext(ctx, "expiry job failed", "expired", st.Expired, "keys_deleted", st.KeysDeleted, "error.message", err.Error())
		}
		return
	}
	if st.Expired > 0 || st.KeysDeleted > 0 {
		log.InfoContext(ctx, "expiry job", "expired", st.Expired, "keys_deleted", st.KeysDeleted,
			"duration_ms", time.Since(began).Milliseconds())
	}
}

// maxLoggedSkips membatasi order_id yang dicatat per putaran (log berbatas).
const maxLoggedSkips = 20

// reportSkips: metrik per alasan dan satu baris log berisi order_id (bukan data pribadi) untuk tindak lanjut ops.
func (j *Job) reportSkips(ctx context.Context, skips []Skip) {
	if len(skips) == 0 {
		return
	}
	byReason := map[string][]string{}
	for _, s := range skips {
		j.skipped.WithLabelValues(s.Reason).Inc()
		if len(byReason[s.Reason]) < maxLoggedSkips {
			byReason[s.Reason] = append(byReason[s.Reason], s.OrderID)
		}
	}
	logging.From(ctx).WarnContext(ctx, "expiry job skipped orders", "count", len(skips),
		"stock_busy", byReason[SkipStockBusy], "stock_inconsistent", byReason[SkipStockInconsistent])
}
