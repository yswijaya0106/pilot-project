package complaint

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/yswijaya0106/pilot-project/internal/platform/logging"
)

const (
	maxAttempts     = 3
	leaseDuration   = 60 * time.Second
	backoffBase     = 10 * time.Second
	breakerFailures = 5
	breakerCooldown = 60 * time.Second
	writeTimeout    = 5 * time.Second
)

// WorkerOptions: nilai bawaan dari plan 004 (G1): tiap 5 s, batch 10, paralel 4, 600 klasifikasi/menit.
type WorkerOptions struct {
	Interval      time.Duration
	Batch         int
	Parallel      int
	RatePerMinute int
}

// Stats adalah hasil satu putaran worker.
type Stats struct {
	Classified, Triaged, Retried, LeaseLost int
}

// Worker mengklasifikasikan keluhan RECEIVED dengan sewa (ADR 0004): klaim singkat FOR UPDATE SKIP LOCKED, panggilan
// model di luar transaksi, hasil ditulis hanya bila sewa masih dipegang.
type Worker struct {
	pool    *pgxpool.Pool
	cls     Classifier
	opts    WorkerOptions
	breaker *breaker
	limiter *limiter
	log     *slog.Logger

	results  *prometheus.CounterVec
	errorsBy *prometheus.CounterVec
	tokens   *prometheus.CounterVec
	latency  prometheus.Histogram
	cost     prometheus.Counter
	circuit  prometheus.Gauge
	queue    prometheus.Gauge
	mu       sync.Mutex
	statsAcc Stats
}

// NewWorker membuat worker dan mendaftarkan metriknya ke reg.
func NewWorker(pool *pgxpool.Pool, cls Classifier, reg prometheus.Registerer, opts WorkerOptions) *Worker {
	if opts.Interval <= 0 {
		opts.Interval = 5 * time.Second
	}
	if opts.Batch <= 0 {
		opts.Batch = 10
	}
	if opts.Parallel <= 0 {
		opts.Parallel = 4
	}
	if opts.RatePerMinute <= 0 {
		opts.RatePerMinute = 600
	}
	w := &Worker{
		pool: pool, cls: cls, opts: opts,
		breaker: newBreaker(breakerFailures, breakerCooldown, time.Now),
		limiter: newLimiter(opts.RatePerMinute, time.Now),
		results: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "complaint_classification_total",
			Help: "Hasil klasifikasi: classified, low_confidence, invalid_output, pii_in_output, provider_failed, retry."}, []string{"result"}),
		errorsBy: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "complaint_llm_errors_total",
			Help: "Kegagalan penyedia per kelas: http_4xx, http_429, http_5xx, timeout, network, bad_format, truncated, empty."}, []string{"class"}),
		tokens: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "complaint_llm_tokens_total",
			Help: "Token LLM: input, output, cache_hit."}, []string{"type"}),
		latency: prometheus.NewHistogram(prometheus.HistogramOpts{Name: "complaint_llm_latency_seconds",
			Help: "Latency panggilan model.", Buckets: []float64{0.25, 0.5, 1, 2, 5, 10, 20}}),
		cost:    prometheus.NewCounter(prometheus.CounterOpts{Name: "complaint_llm_cost_usd_total", Help: "Perkiraan biaya LLM (tabel harga di-pin)."}),
		circuit: prometheus.NewGauge(prometheus.GaugeOpts{Name: "complaint_circuit_open", Help: "1 bila circuit breaker terbuka."}),
		queue:   prometheus.NewGauge(prometheus.GaugeOpts{Name: "complaint_queue_depth", Help: "Keluhan RECEIVED yang menunggu."}),
	}
	reg.MustRegister(w.results, w.errorsBy, w.tokens, w.latency, w.cost, w.circuit, w.queue)
	return w
}

// SetLogger mengganti logger (bawaan: logger dari context).
func (w *Worker) SetLogger(l *slog.Logger) { w.log = l }

func (w *Worker) logger(ctx context.Context) *slog.Logger {
	if w.log != nil {
		return w.log
	}
	return logging.From(ctx)
}

// Run menjalankan putaran tiap Interval sampai ctx dibatalkan.
func (w *Worker) Run(ctx context.Context) {
	t := time.NewTicker(w.opts.Interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if _, err := w.RunOnce(ctx); err != nil && ctx.Err() == nil {
				w.logger(ctx).WarnContext(ctx, "complaint worker failed", "error.message", err.Error())
			}
		}
	}
}

type claimed struct {
	id, orderID, message, traceID, lease string
	attempts                             int
	cust                                 Customer
}

// RunOnce memproses keluhan yang jatuh tempo; batch penuh → batch berikutnya langsung diambil. Dibatasi circuit
// breaker (setengah terbuka: satu keluhan) dan batas global per menit.
func (w *Worker) RunOnce(ctx context.Context) (Stats, error) {
	w.mu.Lock()
	w.statsAcc = Stats{}
	w.mu.Unlock()
	w.updateQueue(ctx)
	var errs []error
	// Klaim per gelombang maksimal Parallel keluhan, langsung diproses: sewa 60 s cukup untuk satu panggilan (20 s),
	// tidak terpakai menunggu gelombang sebelumnya (review security T3, P2). Batch membatasi satu gelombang.
	wave := min(w.opts.Parallel, w.opts.Batch)
	for ctx.Err() == nil {
		want := wave
		if w.breaker.open() {
			want = 1 // keputusan memanggil model diambil per keluhan di process (izin sekali per percobaan)
		}
		k := 0
		for k < want && w.limiter.take() {
			k++
		}
		if k == 0 {
			break
		}
		items, err := w.claim(ctx, k)
		if err != nil {
			errs = append(errs, err)
			break
		}
		errs = append(errs, w.processAll(ctx, items)...)
		if len(items) < k || k < wave {
			break
		}
	}
	w.circuit.Set(boolGauge(w.breaker.open()))
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.statsAcc, errors.Join(errs...)
}

func (w *Worker) processAll(ctx context.Context, items []claimed) []error {
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		errs []error
		sem  = make(chan struct{}, w.opts.Parallel)
	)
	for _, it := range items {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			defer func() {
				// Pertahanan berlapis (review security T3, S5): panic satu keluhan tidak mematikan layanan; sewanya
				// kedaluwarsa dan batas percobaan saat klaim mencegah perulangan tanpa akhir.
				if p := recover(); p != nil {
					w.logger(ctx).ErrorContext(ctx, "complaint worker panic", "complaint_id", it.id, "panic", fmt.Sprint(p))
				}
			}()
			if err := w.process(ctx, it); err != nil {
				mu.Lock()
				errs = append(errs, err)
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return errs
}

func (w *Worker) claim(ctx context.Context, n int) ([]claimed, error) {
	rows, err := w.pool.Query(ctx, `
		WITH picked AS (
			SELECT id FROM complaints
			WHERE status = 'RECEIVED' AND next_attempt_at <= now() AND (lease_until IS NULL OR lease_until < now())
			ORDER BY next_attempt_at, created_at LIMIT $1 FOR UPDATE SKIP LOCKED)
		UPDATE complaints c SET lease_token = gen_random_uuid(), lease_until = now() + make_interval(secs => $2),
			attempts = c.attempts + 1, updated_at = now()
		FROM picked p, orders o
		WHERE c.id = p.id AND o.id = c.order_id
		RETURNING c.id::text, c.order_id::text, c.message, coalesce(c.trace_id, ''), c.lease_token::text, c.attempts,
			o.customer_name, o.customer_email, o.customer_phone, o.shipping_address`, n, leaseDuration.Seconds())
	if err != nil {
		return nil, fmt.Errorf("klaim keluhan: %w", err)
	}
	items, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (claimed, error) {
		var c claimed
		err := r.Scan(&c.id, &c.orderID, &c.message, &c.traceID, &c.lease, &c.attempts,
			&c.cust.Name, &c.cust.Email, &c.cust.Phone, &c.cust.Address)
		return c, err
	})
	if err != nil {
		return nil, fmt.Errorf("klaim keluhan: %w", err)
	}
	return items, nil
}

// outcome adalah hasil satu keluhan untuk ditulis dan dicatat.
type outcome struct {
	status, reason, result string
	r                      Result
}

func (w *Worker) process(ctx context.Context, it claimed) error {
	wctx, cancel := writeCtx(ctx)
	defer cancel()
	if it.attempts > maxAttempts { // sudah diklaim melebihi batas (mis. crash berulang): triase tanpa memanggil model
		return w.finish(wctx, it, Completion{}, outcome{status: StatusTriage, reason: ReasonProviderFailed, result: "provider_failed"}, "")
	}
	tk, ok := w.breaker.allow()
	if !ok {
		return w.release(wctx, it) // circuit terbuka: lepas tanpa memakai percobaan
	}
	comp, err := w.cls.Classify(ctx, MaskForModel(it.message, it.cust))
	if ctx.Err() != nil {
		// Shutdown di tengah panggilan: bukan kegagalan penyedia; lepas sewa dan kembalikan percobaan (P1).
		return w.release(wctx, it)
	}
	w.spend(comp) // biaya/token dicatat segera: panggilan sudah dibayar walau tulisan gagal atau sewa hilang (S6)
	if err != nil {
		w.breaker.fail(tk)
		class := ErrorClass(err)
		w.errorsBy.WithLabelValues(class).Inc()
		return w.retryOrFail(wctx, it, comp, class)
	}
	r, perr := ParseOutput(comp.Content)
	var oc outcome
	switch {
	case errors.Is(perr, ErrEmptyOutput):
		w.breaker.fail(tk)
		w.errorsBy.WithLabelValues("empty").Inc()
		return w.retryOrFail(wctx, it, comp, "empty")
	case perr != nil:
		w.breaker.success(tk)
		oc = outcome{status: StatusTriage, reason: ReasonInvalidOutput, result: "invalid_output"}
	default:
		w.breaker.success(tk)
		st, reason := Decide(r, it.cust)
		oc = outcome{status: st, reason: reason, r: r, result: resultLabel(st, reason)}
	}
	return w.finish(wctx, it, comp, oc, "")
}

// writeCtx: penulisan balik tetap berjalan saat ctx worker dibatalkan (shutdown), dengan batas waktu pendek (P1).
func writeCtx(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), writeTimeout)
}

// spend mencatat token, latency, dan perkiraan biaya satu panggilan.
func (w *Worker) spend(comp Completion) {
	w.tokens.WithLabelValues("input").Add(float64(comp.Usage.Input))
	w.tokens.WithLabelValues("output").Add(float64(comp.Usage.Output))
	w.tokens.WithLabelValues("cache_hit").Add(float64(comp.Usage.CacheHit))
	if comp.Latency > 0 {
		w.latency.Observe(comp.Latency.Seconds())
	}
	w.cost.Add(comp.Usage.CostUSD())
}

func resultLabel(status, reason string) string {
	switch {
	case status == StatusClassified:
		return "classified"
	case reason == ReasonLowConfidence:
		return "low_confidence"
	case reason == ReasonPIIInOutput:
		return "pii_in_output"
	default:
		return "invalid_output"
	}
}

// retryOrFail: gagal sementara → jadwal ulang dengan backoff dan sewa dilepas; percobaan ke-3 → triase.
func (w *Worker) retryOrFail(ctx context.Context, it claimed, comp Completion, errClass string) error {
	if it.attempts >= maxAttempts {
		return w.finish(ctx, it, comp, outcome{status: StatusTriage, reason: ReasonProviderFailed, result: "provider_failed"}, errClass)
	}
	backoff := backoffBase * time.Duration(math.Pow(2, float64(it.attempts-1)))
	tag, err := w.pool.Exec(ctx, `UPDATE complaints SET next_attempt_at = now() + make_interval(secs => $3),
		lease_token = NULL, lease_until = NULL, updated_at = now()
		WHERE id = $1::uuid AND lease_token = $2::uuid AND status = 'RECEIVED'`, it.id, it.lease, backoff.Seconds())
	if err != nil {
		return fmt.Errorf("jadwal ulang keluhan: %w", err)
	}
	if tag.RowsAffected() == 0 {
		w.leaseLost(ctx, it)
		return nil
	}
	w.record(ctx, it, comp, "retry", "", errClass)
	w.add(func(s *Stats) { s.Retried++ })
	return nil
}

// finish menulis status akhir hanya bila sewa masih dipegang (ADR 0004), beserta riwayat.
func (w *Worker) finish(ctx context.Context, it claimed, comp Completion, oc outcome, errClass string) error {
	var lost bool
	err := pgx.BeginFunc(ctx, w.pool, func(tx pgx.Tx) error {
		var cat, pri, sum, reason any
		var conf any
		if oc.status == StatusClassified {
			cat, pri, conf, sum = oc.r.Category, oc.r.Priority, oc.r.Confidence, oc.r.Summary
		} else {
			reason = oc.reason
		}
		tag, err := tx.Exec(ctx, `UPDATE complaints SET status = $3, category = $4, priority = $5, confidence = $6,
			summary = $7, triage_reason = $8, model = $9, prompt_version = $10, lease_token = NULL, lease_until = NULL,
			updated_at = now()
			WHERE id = $1::uuid AND lease_token = $2::uuid AND status = 'RECEIVED'`,
			it.id, it.lease, oc.status, cat, pri, conf, sum, reason, Model, PromptVersion)
		if err != nil {
			return fmt.Errorf("simpan hasil keluhan: %w", err)
		}
		if tag.RowsAffected() == 0 {
			lost = true
			return nil
		}
		if _, err := tx.Exec(ctx, `INSERT INTO complaint_status_history (complaint_id, from_status, to_status, reason)
			VALUES ($1::uuid, 'RECEIVED', $2, $3)`, it.id, oc.status, oc.result); err != nil {
			return fmt.Errorf("riwayat keluhan: %w", err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if lost {
		w.leaseLost(ctx, it)
		return nil
	}
	w.record(ctx, it, comp, oc.result, oc.reason, errClass)
	w.add(func(s *Stats) {
		if oc.status == StatusClassified {
			s.Classified++
		} else {
			s.Triaged++
		}
	})
	return nil
}

// release melepas sewa tanpa memanggil model dan mengembalikan percobaan yang dihitung saat klaim.
func (w *Worker) release(ctx context.Context, it claimed) error {
	if _, err := w.pool.Exec(ctx, `UPDATE complaints SET lease_token = NULL, lease_until = NULL, attempts = attempts - 1,
		updated_at = now() WHERE id = $1::uuid AND lease_token = $2::uuid AND status = 'RECEIVED'`, it.id, it.lease); err != nil {
		return fmt.Errorf("lepas sewa keluhan: %w", err)
	}
	return nil
}

func (w *Worker) leaseLost(ctx context.Context, it claimed) {
	w.add(func(s *Stats) { s.LeaseLost++ })
	w.logger(ctx).WarnContext(ctx, "complaint lease lost", "complaint_id", it.id, "trace_id", it.traceID)
}

// record: satu baris log per klasifikasi + metrik (A7), tanpa teks keluhan, prompt, atau respons mentah.
func (w *Worker) record(ctx context.Context, it claimed, comp Completion, result, reason, errClass string) {
	w.results.WithLabelValues(result).Inc()
	w.logger(ctx).InfoContext(ctx, "complaint classified", "error_class", errClass,
		"complaint_id", it.id, "trace_id", it.traceID, "model", Model, "prompt_version", PromptVersion,
		"attempt", it.attempts, "tokens_in", comp.Usage.Input, "tokens_out", comp.Usage.Output,
		"tokens_cache_hit", comp.Usage.CacheHit, "latency_ms", comp.Latency.Milliseconds(),
		"finish_reason", comp.FinishReason, "result", result, "reason", reason, "cost_usd", comp.Usage.CostUSD())
}

func (w *Worker) add(f func(*Stats)) {
	w.mu.Lock()
	defer w.mu.Unlock()
	f(&w.statsAcc)
}

func (w *Worker) updateQueue(ctx context.Context) {
	var n int
	if err := w.pool.QueryRow(ctx, "SELECT count(*) FROM complaints WHERE status = 'RECEIVED'").Scan(&n); err == nil {
		w.queue.Set(float64(n))
	}
}

func boolGauge(b bool) float64 {
	if b {
		return 1
	}
	return 0
}
