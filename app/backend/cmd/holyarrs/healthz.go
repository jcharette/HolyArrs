package main

import (
	"errors"
	"net/http"
	"sync"
	"time"
)

// Health tools ask every few seconds and several may ask at once, so one look
// at the database answers everybody for a moment. Nobody is ever turned away.
const (
	healthFresh = time.Second      // how long one answer is given again
	healthWait  = 2 * time.Second  // longest wait for the database
	healthStuck = 10 * time.Second // a look that takes longer is given up for a new one
)

var errHealthSlow = errors.New("timed out")

// healthCheck shares one look at the database between callers. The zero value
// is ready to use.
type healthCheck struct {
	mu   sync.Mutex
	last *healthLook
}

// healthLook is one look; err and at are set before done closes.
type healthLook struct {
	began time.Time
	done  chan struct{}
	err   error
	at    time.Time
}

// ask answers from the last look while it is fresh or still going on, else it
// starts one. A database that hangs holds one look per healthStuck, not one
// per caller.
func (c *healthCheck) ask(look func() error) error {
	c.mu.Lock()
	l := c.last
	if l != nil {
		select {
		case <-l.done:
			if time.Since(l.at) >= healthFresh {
				l = nil
			}
		default:
			if time.Since(l.began) >= healthStuck {
				l = nil
			}
		}
	}
	if l == nil {
		l = &healthLook{began: time.Now(), done: make(chan struct{})}
		c.last = l
		go func(l *healthLook) {
			l.err = look()
			l.at = time.Now()
			close(l.done)
		}(l)
	}
	c.mu.Unlock()
	late := time.NewTimer(healthWait)
	defer late.Stop()
	select {
	case <-l.done:
		return l.err
	case <-late.C:
		return errHealthSlow
	}
}

// healthz is open to everyone: it says only whether the database answers.
// It waits at most 2 s, so a busy database answers 503 well inside the
// health check's own 5 s limit instead of hanging it.
func (a *handlers) healthz(w http.ResponseWriter, _ *http.Request) {
	if err := a.healthDB.ask(func() error { _, err := a.s.Store.Version(); return err }); err != nil {
		http.Error(w, "database not answering\n", http.StatusServiceUnavailable)
		return
	}
	_, _ = w.Write([]byte("ok\n"))
}
