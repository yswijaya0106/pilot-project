package complaint

import (
	"sync"
	"time"
)

// breaker: circuit breaker per instance (ADR 0004). Tertutup → terbuka setelah threshold kegagalan beruntun →
// setelah cooldown setengah terbuka (tepat satu percobaan) → berhasil: tertutup; gagal: terbuka lagi.
type breaker struct {
	mu        sync.Mutex
	threshold int
	cooldown  time.Duration
	now       func() time.Time
	failures  int
	openUntil time.Time
	probing   bool
}

func newBreaker(threshold int, cooldown time.Duration, now func() time.Time) *breaker {
	return &breaker{threshold: threshold, cooldown: cooldown, now: now}
}

func (b *breaker) allow() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.failures < b.threshold {
		return true
	}
	if b.now().Before(b.openUntil) || b.probing {
		return false
	}
	b.probing = true
	return true
}

func (b *breaker) open() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.failures >= b.threshold
}

func (b *breaker) success() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.failures, b.probing = 0, false
}

func (b *breaker) fail() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.failures++
	b.probing = false
	if b.failures >= b.threshold {
		b.openUntil = b.now().Add(b.cooldown)
	}
}

// limiter: token bucket per instance — batas global klasifikasi per menit (keputusan PO 2026-12-07).
type limiter struct {
	mu       sync.Mutex
	capacity float64
	tokens   float64
	perSec   float64
	last     time.Time
	now      func() time.Time
}

func newLimiter(perMinute int, now func() time.Time) *limiter {
	c := float64(perMinute)
	return &limiter{capacity: c, tokens: c, perSec: c / 60, last: now(), now: now}
}

func (l *limiter) take() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	t := l.now()
	l.tokens = min(l.capacity, l.tokens+t.Sub(l.last).Seconds()*l.perSec)
	l.last = t
	if l.tokens < 1 {
		return false
	}
	l.tokens--
	return true
}
