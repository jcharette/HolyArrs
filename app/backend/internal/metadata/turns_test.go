package metadata

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

func as(ctx context.Context, person int64) context.Context {
	return webserver.ContextWith(ctx, webserver.Caller{UserID: person})
}

// Someone with many requests waiting does not hold up the next person.
func TestGatePeopleTakeTurns(t *testing.T) {
	t.Parallel()
	g := &Gate{Next: &gateNext{}}
	busy, stop := context.WithCancel(as(context.Background(), 1))
	var wg sync.WaitGroup
	defer wg.Wait()
	defer stop()
	for range int(gateBurst) + 300 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = g.RoundTrip(gateReq(t, busy))
		}()
	}
	time.Sleep(100 * time.Millisecond)
	for i := range 3 {
		ctx, cancel := context.WithTimeout(as(context.Background(), 2), 2*time.Second)
		if _, err := g.RoundTrip(gateReq(t, ctx)); err != nil {
			t.Fatalf("request %d of the second person: %v", i, err)
		}
		cancel()
	}
}

// Searches a person dropped while they waited hold up nobody after them.
func TestDroppedLookupsUseNoSlot(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"results":[]}`)) }))
	defer srv.Close()
	tm := &TMDB{BaseURL: srv.URL, Access: func(context.Context) (string, error) { return "x", nil }}
	g := &getter{gap: 50 * time.Millisecond}
	for name, ask := range map[string]func(ctx context.Context, q string) error{
		"TMDB":   func(ctx context.Context, q string) error { _, err := tm.Search(ctx, q, 0); return err },
		"others": func(ctx context.Context, _ string) error { return g.wait(ctx) },
	} {
		gone, cancel := context.WithTimeout(as(context.Background(), 1), 100*time.Millisecond)
		var wg sync.WaitGroup
		for i := range 200 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_ = ask(gone, strconv.Itoa(i))
			}()
		}
		wg.Wait()
		cancel()
		ctx, stop := context.WithTimeout(as(context.Background(), 2), 2*time.Second)
		if err := ask(ctx, "next"); err != nil {
			t.Errorf("%s: the next person's lookup: %v", name, err)
		}
		stop()
	}
}

// One person's waiting requests keep their order and the pace.
func TestTurnsKeepOrderAndPace(t *testing.T) {
	t.Parallel()
	var tr turns
	var last time.Time
	var mu sync.Mutex
	var got []int
	due := func() (d time.Duration) {
		last, d = slot(last, 20*time.Millisecond)
		return d
	}
	start := time.Now()
	var wg sync.WaitGroup
	for i := range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = tr.wait(context.Background(), func() time.Duration {
				return due()
			})
			mu.Lock()
			got = append(got, i)
			mu.Unlock()
		}()
		time.Sleep(time.Millisecond)
	}
	wg.Wait()
	if d := time.Since(start); d < 150*time.Millisecond {
		t.Fatalf("10 requests 20 ms apart went in %v", d)
	}
	for i, n := range got {
		if i != n {
			t.Fatalf("order %v", got)
		}
	}
}
