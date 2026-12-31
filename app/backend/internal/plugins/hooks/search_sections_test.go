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

func TestSearchSections(t *testing.T) {
	g := newRig(t, map[string][]string{
		"good": {"pages.search-section"},
		"bad":  {"pages.search-section"},
	})
	g.h.HostOK = func(plugin, host string) bool { return host == "dvr.example" }

	var called atomic.Int32
	var gotQuery, gotScope atomic.Value
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Good provider returns valid plain-data card and records payload.
	go func() {
		for {
			w := g.do(plug("good"), "GET", "/api/v1/plugin-hooks/search", "")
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
			var in struct {
				Query string `json:"query"`
				Scope string `json:"scope"`
			}
			_ = json.Unmarshal(j.Payload, &in)
			gotQuery.Store(in.Query)
			gotScope.Store(in.Scope)
			card := `{"title":"Live TV","rows":[{"value":"LIVE","text":"Bruins Game","sub":"NESN","link":"http://dvr.example/admin"}]}`
			ans, _ := json.Marshal(map[string]any{"job": j.ID, "data": json.RawMessage(card)})
			g.do(plug("good"), "POST", "/api/v1/plugin-hooks/search", string(ans))
		}
	}()

	// Bad provider returns markup / unknown field, which must be omitted.
	go func() {
		for {
			w := g.do(plug("bad"), "GET", "/api/v1/plugin-hooks/search", "")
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
			bad := `{"title":"<script>","rows":[{"text":"nope"}],"extra":true}`
			ans, _ := json.Marshal(map[string]any{"job": j.ID, "data": json.RawMessage(bad)})
			g.do(plug("bad"), "POST", "/api/v1/plugin-hooks/search", string(ans))
		}
	}()

	// Wait until both providers are registered as polling.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(g.h.Reg.Broker.Providers(Search)) == 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(g.h.Reg.Broker.Providers(Search)) != 2 {
		t.Fatalf("expected 2 search providers, got %v", g.h.Reg.Broker.Providers(Search))
	}

	user := &webserver.Caller{UserID: 2, Role: webserver.RoleMember}

	// Empty query does not call providers.
	w := g.do(user, "GET", "/api/v1/search/plugin-sections?q=%20%20", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"sections":[]`) || called.Load() != 0 {
		t.Fatalf("empty query: code=%d body=%s called=%d", w.Code, w.Body.String(), called.Load())
	}

	// Overlong query returns 400.
	longQ := strings.Repeat("a", textMax+1)
	w = g.do(user, "GET", "/api/v1/search/plugin-sections?q="+longQ, "")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("long query: got %d want 400", w.Code)
	}

	// Age-limited viewer never calls providers.
	kid := &webserver.Caller{UserID: 3, Role: webserver.RoleMember, MaxRating: "PG"}
	w = g.do(kid, "GET", "/api/v1/search/plugin-sections?q=bruins&scope=all", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"sections":[]`) || called.Load() != 0 {
		t.Fatalf("kid query: code=%d body=%s called=%d", w.Code, w.Body.String(), called.Load())
	}

	// Unknown scope normalizes to "all"; valid card succeeds and bad card is omitted.
	w = g.do(user, "GET", "/api/v1/search/plugin-sections?q=bruins&scope=invalid", "")
	if w.Code != http.StatusOK {
		t.Fatalf("valid query: %d %s", w.Code, w.Body.String())
	}
	var out struct {
		Sections []Widget `json:"sections"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(out.Sections) != 1 || out.Sections[0].Plugin != "good" || out.Sections[0].Rows[0].Text != "Bruins Game" {
		t.Fatalf("unexpected sections: %+v", out.Sections)
	}
	if gotQuery.Load() != "bruins" || gotScope.Load() != "all" {
		t.Fatalf("provider saw query=%v scope=%v", gotQuery.Load(), gotScope.Load())
	}

	// Movie scope passes through unchanged.
	w = g.do(user, "GET", "/api/v1/search/plugin-sections?q=dune&scope=movie", "")
	if w.Code != http.StatusOK || gotScope.Load() != "movie" {
		t.Fatalf("movie scope: code=%d scope=%v", w.Code, gotScope.Load())
	}

	// Non-plugin caller to plugin hook endpoints gets 403.
	if w := g.do(user, "GET", "/api/v1/plugin-hooks/search", ""); w.Code != http.StatusForbidden {
		t.Fatalf("non-plugin GET hook: %d", w.Code)
	}
	if w := g.do(user, "POST", "/api/v1/plugin-hooks/search", `{"job":"x"}`); w.Code != http.StatusForbidden {
		t.Fatalf("non-plugin POST hook: %d", w.Code)
	}
}
