package metadata

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

// turns is the row of requests waiting to go out to one place. They go one
// person at a time in turn, so someone with many requests waiting does not
// hold up the others, and a request that gave up uses no slot. Work without a
// signed-in person is one more in the row. Zero value ready.
type turns struct {
	mu sync.Mutex
	// due takes the next slot and answers 0, or says how long until there
	// is one.
	due func() time.Duration
	// rows holds each person's requests in order; next is whose go it is.
	rows  map[int64][]chan struct{}
	next  []int64
	timer *time.Timer
}

// wait waits for this request's go.
func (t *turns) wait(ctx context.Context, due func() time.Duration) error {
	c, _ := webserver.From(ctx)
	who := c.UserID
	ready := make(chan struct{})
	t.mu.Lock()
	t.due = due
	if t.rows == nil {
		t.rows = map[int64][]chan struct{}{}
	}
	if len(t.rows[who]) == 0 {
		t.next = append(t.next, who)
	}
	t.rows[who] = append(t.rows[who], ready)
	t.letGo()
	t.mu.Unlock()
	select {
	case <-ready:
		return nil
	case <-ctx.Done():
		if t.leave(who, ready) {
			return ctx.Err()
		}
		return nil // let go at the same moment: the slot is spent either way
	}
}

// letGo lets requests go while there are slots, one person after the other,
// and sets the timer for the next slot. t.mu is held.
func (t *turns) letGo() {
	for len(t.next) > 0 {
		if d := t.due(); d > 0 {
			if t.timer == nil {
				t.timer = time.AfterFunc(max(d, time.Millisecond), func() {
					t.mu.Lock()
					defer t.mu.Unlock()
					t.timer = nil
					t.letGo()
				})
			}
			return
		}
		who := t.next[0]
		t.next = t.next[1:]
		q := t.rows[who]
		close(q[0])
		if len(q) > 1 {
			t.rows[who] = q[1:]
			t.next = append(t.next, who)
		} else {
			delete(t.rows, who)
		}
	}
}

// leave takes a request that gave up out of the row; false when it was
// already let go.
func (t *turns) leave(who int64, ready chan struct{}) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	i := slices.Index(t.rows[who], ready)
	if i < 0 {
		return false
	}
	if q := slices.Delete(t.rows[who], i, i+1); len(q) > 0 {
		t.rows[who] = q
		return true
	}
	delete(t.rows, who)
	t.next = slices.DeleteFunc(t.next, func(x int64) bool { return x == who })
	return true
}

// slot is the time to put down for a request that goes now, gap after last,
// or how long until one may. A timer that fires a little late keeps the pace.
func slot(last time.Time, gap time.Duration) (time.Time, time.Duration) {
	now, next := time.Now(), last.Add(gap)
	if d := next.Sub(now); d > 0 {
		return last, d
	}
	if now.Sub(next) > min(gap, 20*time.Millisecond) {
		next = now
	}
	return next, 0
}
