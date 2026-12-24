package oauth

import (
	"sync"
	"time"
)

// FailureLimiter tracks failed or counted events over a sliding window.
type FailureLimiter struct {
	max    int
	window time.Duration

	mu         sync.Mutex
	timestamps []time.Time
}

// NewFailureLimiter returns a limiter allowing max events per window.
func NewFailureLimiter(max int, window time.Duration) *FailureLimiter {
	return &FailureLimiter{
		max:    max,
		window: window,
	}
}

func (l *FailureLimiter) prune(now time.Time) {
	cutoff := now.Add(-l.window)
	idx := 0
	for idx < len(l.timestamps) && !l.timestamps[idx].After(cutoff) {
		idx++
	}
	if idx > 0 {
		l.timestamps = append(l.timestamps[:0], l.timestamps[idx:]...)
	}
}

// Blocked reports whether the limiter has reached its cap.
func (l *FailureLimiter) Blocked() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.prune(time.Now())
	return len(l.timestamps) >= l.max
}

// RecordFailure records a single failure event.
func (l *FailureLimiter) RecordFailure() {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	l.prune(now)
	l.timestamps = append(l.timestamps, now)
}

// Allow records an attempt if under the limit and returns whether it is permitted.
func (l *FailureLimiter) Allow() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	l.prune(now)
	if len(l.timestamps) >= l.max {
		return false
	}
	l.timestamps = append(l.timestamps, now)
	return true
}
