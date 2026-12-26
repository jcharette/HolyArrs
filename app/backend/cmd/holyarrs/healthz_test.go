package main

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Many callers at once share one look at the database, and a fresh answer is
// given again; after that the database is asked anew.
func TestHealthCheckSharesOneLook(t *testing.T) {
	var c healthCheck
	var looks atomic.Int32
	open := make(chan struct{})
	look := func() error { looks.Add(1); <-open; return nil }
	var wg sync.WaitGroup
	for range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := c.ask(look); err != nil {
				t.Errorf("ask: %v", err)
			}
		}()
	}
	time.Sleep(50 * time.Millisecond)
	close(open)
	wg.Wait()
	if n := looks.Load(); n != 1 {
		t.Fatalf("%d looks for 50 callers, want 1", n)
	}
	bad := errors.New("gone")
	broken := func() error { looks.Add(1); return bad }
	c.last.at = time.Now().Add(-healthFresh)
	if err := c.ask(broken); !errors.Is(err, bad) {
		t.Fatalf("an old answer was given again: %v", err)
	}
	c.last.at = time.Now().Add(-healthFresh)
	if err := c.ask(func() error { return nil }); err != nil {
		t.Fatalf("a failure outlived its moment: %v", err)
	}
}

// A database that hangs answers every caller in time and holds one look only;
// once it answers again, so does the check.
func TestHealthCheckHangingDatabase(t *testing.T) {
	t.Parallel()
	var c healthCheck
	var looks atomic.Int32
	open := make(chan struct{})
	look := func() error { looks.Add(1); <-open; return nil }
	var wg sync.WaitGroup
	start := time.Now()
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := c.ask(look); !errors.Is(err, errHealthSlow) {
				t.Errorf("ask: %v", err)
			}
		}()
	}
	wg.Wait()
	if d := time.Since(start); d > healthWait+2*time.Second {
		t.Fatalf("answered after %s", d)
	}
	if n := looks.Load(); n != 1 {
		t.Fatalf("%d looks hang, want 1", n)
	}
	// A look that never comes back does not keep the answer bad for ever.
	stuck := c.last
	c.mu.Lock()
	stuck.began = time.Now().Add(-healthStuck)
	c.mu.Unlock()
	if err := c.ask(func() error { return nil }); err != nil {
		t.Fatalf("a stuck look was not given up: %v", err)
	}
	close(open)
	<-stuck.done
	if err := c.ask(look); err != nil {
		t.Fatalf("still failing: %v", err)
	}
}
