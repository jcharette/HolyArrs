package discover

import (
	"context"
	"testing"
	"time"
)

// Each person has their own count, and it starts over each minute.
func TestSuggestLimitPerPersonAndMinute(t *testing.T) {
	var l suggestLimit
	now := time.Now()
	for range SuggestPerMinute {
		if !l.within(1, now) {
			t.Fatal("held back within the minute's share")
		}
	}
	if l.within(1, now.Add(59*time.Second)) || !l.within(2, now) || !l.within(1, now.Add(time.Minute)) {
		t.Fatal("not a share a minute for each person")
	}
}

// Past the minute one person's answers go one at a time; others don't wait.
func TestSuggestLimitOneAtATime(t *testing.T) {
	var l suggestLimit
	done, ok := l.alone(context.Background(), 1)
	if !ok {
		t.Fatal("the first waited")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, ok := l.alone(ctx, 1); ok {
		t.Fatal("two at once for one person")
	}
	if _, ok := l.alone(context.Background(), 2); !ok {
		t.Fatal("another person waited")
	}
	done()
	if _, ok := l.alone(context.Background(), 1); !ok {
		t.Fatal("the place was not given back")
	}
}
