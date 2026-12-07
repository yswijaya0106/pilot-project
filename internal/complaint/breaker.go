package complaint

import (
	"sync"
	"time"
)

// breaker: circuit breaker per instance (ADR 0004). Tertutup → terbuka setelah threshold kegagalan beruntun →
// setelah cooldown setengah terbuka (tepat satu probe) → probe berhasil: tertutup; gagal: terbuka lagi.
// Setiap izin membawa generasi: hasil panggilan basi (dimulai sebelum status berubah) diabaikan, sehingga sukses lama
// tidak menutup breaker yang baru terbuka dan kegagalan lama tidak membuka probe kedua (review security T3, P3).
type breaker struct {
	mu        sync.Mutex
	threshold int
	cooldown  time.Duration
	now       func() time.Time
	failures  int
	isOpen    bool
	openUntil time.Time
	probing   bool
	gen       uint64
}

// ticket adalah izin satu panggilan.
type ticket struct {
	gen   uint64
	probe bool
}

func newBreaker(threshold int, cooldown time.Duration, now func() time.Time) *breaker {
	return &breaker{threshold: threshold, cooldown: cooldown, now: now}
}

func (b *breaker) allow() (ticket, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.isOpen {
		return ticket{gen: b.gen}, true
	}
	if b.now().Before(b.openUntil) || b.probing {
		return ticket{}, false
	}
	b.probing = true
	return ticket{gen: b.gen, probe: true}, true
}

func (b *breaker) open() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.isOpen
}

func (b *breaker) success(t ticket) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if t.gen != b.gen {
		return
	}
	if b.isOpen {
		if t.probe {
			b.isOpen, b.probing, b.failures = false, false, 0
			b.gen++
		}
		return
	}
	b.failures = 0
}

func (b *breaker) fail(t ticket) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if t.gen != b.gen {
		return
	}
	if b.isOpen {
		if t.probe {
			b.probing = false
			b.openUntil = b.now().Add(b.cooldown)
			b.gen++
		}
		return
	}
	b.failures++
	if b.failures >= b.threshold {
		b.isOpen, b.openUntil = true, b.now().Add(b.cooldown)
		b.gen++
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
