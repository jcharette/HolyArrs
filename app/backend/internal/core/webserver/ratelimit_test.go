package webserver

import (
	"testing"
	"time"
)

func TestMinuteLimitSlidingWindowAndCap(t *testing.T) {
	t.Parallel()
	var l MinuteLimit
	l.MaxKeys = 2
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)

	if !l.Allow("a", 2, now) || !l.Allow("a", 2, now.Add(10*time.Second)) {
		t.Fatal("first two hits for a should pass")
	}
	if l.Allow("a", 2, now.Add(20*time.Second)) {
		t.Fatal("third hit within minute for a should fail")
	}
	if !l.Allow("b", 2, now.Add(20*time.Second)) {
		t.Fatal("first hit for b should pass")
	}
	if l.Allow("c", 2, now.Add(20*time.Second)) {
		t.Fatal("third active key should be rejected when MaxKeys is full")
	}
	// After the first hit expires, a is allowed again.
	if !l.Allow("a", 2, now.Add(61*time.Second)) {
		t.Fatal("hit after oldest entry expired should pass")
	}
	// After all active keys expire, eviction frees capacity for c.
	if !l.Allow("c", 2, now.Add(125*time.Second)) {
		t.Fatal("new key should pass after stale keys are evicted")
	}
}
