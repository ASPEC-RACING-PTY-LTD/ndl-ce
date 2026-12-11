package hosting

import (
	"sync"
	"time"
)

// DefaultRateLimit applies when an integration sets none.
const DefaultRateLimit = 120

// Limiter is a token bucket per integration: up to perMinute requests a
// minute, with bursts up to the same number.
type Limiter struct {
	mu      sync.Mutex
	buckets map[string]*bucket
	Now     func() time.Time
}

type bucket struct {
	tokens float64
	last   time.Time
}

// Allow takes one token for key. retry is how long until the next token
// when it refuses.
func (l *Limiter) Allow(key string, perMinute int) (ok bool, retry time.Duration) {
	if perMinute <= 0 {
		perMinute = DefaultRateLimit
	}
	now := time.Now()
	if l.Now != nil {
		now = l.Now()
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.buckets == nil {
		l.buckets = map[string]*bucket{}
	}
	b, found := l.buckets[key]
	capacity := float64(perMinute)
	rate := capacity / 60.0
	if !found {
		b = &bucket{tokens: capacity, last: now}
		l.buckets[key] = b
	}
	b.tokens = min(capacity, b.tokens+now.Sub(b.last).Seconds()*rate)
	b.last = now
	if b.tokens >= 1 {
		b.tokens--
		return true, 0
	}
	return false, time.Duration((1 - b.tokens) / rate * float64(time.Second))
}
