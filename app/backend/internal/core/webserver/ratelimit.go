package webserver

import (
	"sync"
	"time"
)

const defaultLimitKeys = 10000

// MinuteLimit is a bounded per-key sliding-window rate limiter over one minute.
// The zero value is ready to use with MaxKeys defaulting to 10000.
type MinuteLimit struct {
	MaxKeys int

	mu   sync.Mutex
	hits map[string][]time.Time
}

// Allow records one request for key at now and reports whether it is within maxPerMin per minute.
func (l *MinuteLimit) Allow(key string, maxPerMin int, now time.Time) bool {
	if maxPerMin <= 0 {
		return true
	}
	maxKeys := l.MaxKeys
	if maxKeys <= 0 {
		maxKeys = defaultLimitKeys
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.hits == nil {
		l.hits = make(map[string][]time.Time)
	}
	kept := trimOld(l.hits[key], now)
	if len(kept) == 0 && len(l.hits) >= maxKeys {
		// Evict expired keys before rejecting a new key under memory pressure.
		for k, ts := range l.hits {
			t := trimOld(ts, now)
			if len(t) == 0 {
				delete(l.hits, k)
			} else {
				l.hits[k] = t
			}
		}
		if len(l.hits) >= maxKeys {
			return false
		}
	}
	if len(kept) >= maxPerMin {
		l.hits[key] = kept
		return false
	}
	l.hits[key] = append(kept, now)
	return true
}

func trimOld(ts []time.Time, now time.Time) []time.Time {
	if len(ts) == 0 {
		return nil
	}
	kept := ts[:0]
	for _, t := range ts {
		if now.Sub(t) < time.Minute {
			kept = append(kept, t)
		}
	}
	return kept
}
