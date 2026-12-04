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
	duration prometheus.Histogram
}

// NewJob membuat Job dan mendaftarkan metrik order_expired_total, idempotency_keys_deleted_total, dan
// expiry_job_duration_seconds ke reg.
func NewJob(exp Expirer, interval time.Duration, reg prometheus.Registerer) *Job {
	j := &Job{
		exp:      exp,
		interval: interval,
		expired:  prometheus.NewCounter(prometheus.CounterOpts{Name: "order_expired_total", Help: "Order yang dikedaluwarsakan job."}),
		deleted:  prometheus.NewCounter(prometheus.CounterOpts{Name: "idempotency_keys_deleted_total", Help: "Respons idempotency > 24 jam yang dihapus."}),
		duration: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name: "expiry_job_duration_seconds", Help: "Durasi satu putaran job kedaluwarsa.",
			Buckets: []float64{0.01, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10},
		}),
	}
	reg.MustRegister(j.expired, j.deleted, j.duration)
	return j
}

// Expired mengembalikan counter order_expired_total (untuk test).
func (j *Job) Expired() prometheus.Counter { return j.expired }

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
	if err != nil {
		if ctx.Err() == nil {
			log.WarnContext(ctx, "expiry job failed", "expired", st.Expired, "error.message", err.Error())
		}
		return
	}
	if st.Expired > 0 || st.KeysDeleted > 0 {
		log.InfoContext(ctx, "expiry job", "expired", st.Expired, "keys_deleted", st.KeysDeleted,
			"duration_ms", time.Since(began).Milliseconds())
	}
}
