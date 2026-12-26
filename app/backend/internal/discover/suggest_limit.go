package discover

import (
	"context"
	"sync"
	"time"
)

// SuggestPerMinute is how many of a person's live search answers a minute
// also look outside the Library. More are answered from the Library only, one
// at a time.
const SuggestPerMinute = 120

// suggestLimit counts each person's live search answers. Zero value ready.
type suggestLimit struct {
	mu    sync.Mutex
	start time.Time
	n     map[int64]int
	// busy holds one place for each person who went past the minute.
	busy map[int64]chan struct{}
}

// within counts one more answer and says whether it may look outside.
func (l *suggestLimit) within(who int64, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.n == nil || now.Sub(l.start) >= time.Minute {
		l.start, l.n = now, map[int64]int{}
	}
	if l.n[who] >= SuggestPerMinute {
		return false
	}
	l.n[who]++
	return true
}

// alone waits until the person's other answers past the minute are done;
// false when ctx ended first.
func (l *suggestLimit) alone(ctx context.Context, who int64) (done func(), ok bool) {
	l.mu.Lock()
	if l.busy == nil {
		l.busy = map[int64]chan struct{}{}
	}
	c := l.busy[who]
	if c == nil {
		c = make(chan struct{}, 1)
		l.busy[who] = c
	}
	l.mu.Unlock()
	select {
	case c <- struct{}{}:
		return func() { <-c }, true
	case <-ctx.Done():
		return nil, false
	}
}
