package requests

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

// A member's asks stop past the limit for a minute, whatever becomes of them;
// other people and people who approve go on.
func TestAskLimitPerMinute(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	who := r.ana
	h := &AskHandlers{Svc: r.svc, Store: r.st, Person: func(*http.Request) Person { return who }, ShowError: func(w http.ResponseWriter, err error) { http.Error(w, err.Error(), 502) }}
	m := http.NewServeMux()
	h.Routes(m)
	ask := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		m.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/asks", strings.NewReader(`{"id":"tmdb:693134"}`)))
		return w
	}
	for i := range asksPerMinute {
		if w := ask(); w.Code == http.StatusTooManyRequests {
			t.Fatalf("ask %d refused: %s", i+1, w.Body)
		}
	}
	if w := ask(); w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") != "60" {
		t.Fatalf("past the limit: %d %s", w.Code, w.Body)
	}
	who = r.bo
	if w := ask(); w.Code != http.StatusOK {
		t.Fatalf("someone else: %d %s", w.Code, w.Body)
	}
	who = r.luis
	for i := range asksPerMinute + 5 {
		if w := ask(); w.Code == http.StatusTooManyRequests {
			t.Fatalf("a person who approves was refused at %d", i+1)
		}
	}
	who = r.ana
	h.askBurstLimit = webserver.MinuteLimit{} // as after a minute; the window itself is tested with MinuteLimit
	if w := ask(); w.Code != http.StatusOK {
		t.Fatalf("a minute later: %d %s", w.Code, w.Body)
	}
}
