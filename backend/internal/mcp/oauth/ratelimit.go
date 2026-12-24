package oauth

import (
	"sync"
	"time"
)

// maxLimiterKeys bounds how many distinct clients a KeyedLimiter remembers.
const maxLimiterKeys = 10000

// KeyedLimiter counts events per key (client IP) over a sliding window, holding
// at most maxKeys keys in memory.
type KeyedLimiter struct {
	max     int
	window  time.Duration
	maxKeys int

	mu     sync.Mutex
	events map[string][]time.Time
}

// NewKeyedLimiter returns a limiter allowing max events per window for each key.
func NewKeyedLimiter(max int, window time.Duration) *KeyedLimiter {
	return &KeyedLimiter{
		max:     max,
		window:  window,
		maxKeys: maxLimiterKeys,
		events:  make(map[string][]time.Time),
	}
}

func (l *KeyedLimiter) pruned(key string, now time.Time) []time.Time {
	cutoff := now.Add(-l.window)
	events := l.events[key]
	idx := 0
	for idx < len(events) && !events[idx].After(cutoff) {
		idx++
	}
	return events[idx:]
}

// evict makes room for one more key: expired keys go first, otherwise the key
// that has been quiet the longest.
func (l *KeyedLimiter) evict(now time.Time) {
	cutoff := now.Add(-l.window)
	oldestKey, oldest := "", now
	for key, events := range l.events {
		last := events[len(events)-1]
		if !last.After(cutoff) {
			delete(l.events, key)
			continue
		}
		if oldestKey == "" || last.Before(oldest) {
			oldestKey, oldest = key, last
		}
	}
	if len(l.events) >= l.maxKeys {
		delete(l.events, oldestKey)
	}
}

// Allow atomically records an event for key if it is under the limit and
// reports whether it was permitted. Checking and recording in one step keeps
// concurrent callers from slipping past the cap.
func (l *KeyedLimiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	events := l.pruned(key, now)
	if len(events) >= l.max {
		l.events[key] = events
		return false
	}
	if _, known := l.events[key]; !known && len(l.events) >= l.maxKeys {
		l.evict(now)
	}
	l.events[key] = append(events, now)
	return true
}

// Release takes back the most recent event recorded for key, for attempts that
// should not count against it (a successful sign-in).
func (l *KeyedLimiter) Release(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	events := l.events[key]
	if len(events) <= 1 {
		delete(l.events, key)
		return
	}
	l.events[key] = events[:len(events)-1]
}
