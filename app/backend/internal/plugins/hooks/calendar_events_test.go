package hooks

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

func TestCalendarEvents(t *testing.T) {
	g := newRig(t, map[string][]string{
		"good": {"pages.calendar"},
		"bad":  {"pages.calendar"},
	})
	g.h.HostOK = func(plugin, host string) bool { return host == "dvr.example" }

	var called atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go func() {
		for {
			w := g.do(plug("good"), "GET", "/api/v1/plugin-hooks/calendar", "")
			if w.Code != http.StatusOK {
				if ctx.Err() != nil {
					return
				}
				time.Sleep(10 * time.Millisecond)
				continue
			}
			var j Job
			if json.Unmarshal(w.Body.Bytes(), &j) != nil {
				continue
			}
			called.Add(1)
			events := `[
				{"date":"2026-12-31","time":"7:00 PM","at":"2026-12-31T19:00:00Z","title":"Bruins at Sabres","sub":"NESN","badge":"REC · Ch 6086","link":"http://dvr.example/dvr"},
				{"date":"2027-01-05","title":"Out of range","badge":"REC"}
			]`
			ans, _ := json.Marshal(map[string]any{"job": j.ID, "data": json.RawMessage(events)})
			g.do(plug("good"), "POST", "/api/v1/plugin-hooks/calendar", string(ans))
		}
	}()

	go func() {
		for {
			w := g.do(plug("bad"), "GET", "/api/v1/plugin-hooks/calendar", "")
			if w.Code != http.StatusOK {
				if ctx.Err() != nil {
					return
				}
				time.Sleep(10 * time.Millisecond)
				continue
			}
			var j Job
			if json.Unmarshal(w.Body.Bytes(), &j) != nil {
				continue
			}
			bad := `[{"date":"2026-12-31","title":"<script>x</script>"}]`
			ans, _ := json.Marshal(map[string]any{"job": j.ID, "data": json.RawMessage(bad)})
			g.do(plug("bad"), "POST", "/api/v1/plugin-hooks/calendar", string(ans))
		}
	}()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(g.h.Reg.Broker.Providers(Calendar)) == 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(g.h.Reg.Broker.Providers(Calendar)) != 2 {
		t.Fatalf("expected 2 calendar providers, got %v", g.h.Reg.Broker.Providers(Calendar))
	}

	user := &webserver.Caller{UserID: 2, Role: webserver.RoleMember}

	// Bad date/range returns 400.
	if w := g.do(user, "GET", "/api/v1/calendar/plugin-events?from=2026-13-01", ""); w.Code != http.StatusBadRequest {
		t.Fatalf("bad from: %d", w.Code)
	}
	if w := g.do(user, "GET", "/api/v1/calendar/plugin-events?from=2026-12-31&to=2026-12-01", ""); w.Code != http.StatusBadRequest {
		t.Fatalf("bad range: %d", w.Code)
	}

	// Age-limited viewer never calls providers.
	kid := &webserver.Caller{UserID: 3, Role: webserver.RoleMember, MaxRating: "PG"}
	w := g.do(kid, "GET", "/api/v1/calendar/plugin-events?from=2026-12-30&to=2027-01-02", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"events":[]`) || called.Load() != 0 {
		t.Fatalf("kid calendar: code=%d body=%s called=%d", w.Code, w.Body.String(), called.Load())
	}

	// Valid range keeps in-range event and drops bad provider + out-of-range event.
	w = g.do(user, "GET", "/api/v1/calendar/plugin-events?from=2026-12-30&to=2027-01-02", "")
	if w.Code != http.StatusOK {
		t.Fatalf("valid calendar: %d %s", w.Code, w.Body.String())
	}
	var out struct {
		Events []PluginCalendarEvent `json:"events"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(out.Events) != 1 || out.Events[0].Plugin != "good" || out.Events[0].Title != "Bruins at Sabres" {
		t.Fatalf("unexpected events: %+v", out.Events)
	}

	// Non-plugin caller gets 403 on plugin hook routes.
	if w := g.do(user, "GET", "/api/v1/plugin-hooks/calendar", ""); w.Code != http.StatusForbidden {
		t.Fatalf("non-plugin GET hook: %d", w.Code)
	}
	if w := g.do(user, "POST", "/api/v1/plugin-hooks/calendar", `{"job":"x"}`); w.Code != http.StatusForbidden {
		t.Fatalf("non-plugin POST hook: %d", w.Code)
	}
}
