package hooks

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

// A page's files load while the person who opened it is signed in and may still
// open it. A refused file never reaches the plugin, which may act on one.
func TestPageFilesFollowThePerson(t *testing.T) {
	grants := map[string][]string{"player": {"pages.add"}}
	g := newRig(t, grants)
	asked := make(chan string, 32)
	stub(t, g.h.Reg.Broker, "player", Pages, func(j Job) Answer {
		var in struct{ Path string }
		_ = json.Unmarshal(j.Payload, &in)
		asked <- in.Path
		raw, _ := json.Marshal(FeedAnswer{Status: 200, Body: []byte("x")})
		return Answer{Data: raw}
	})
	if w := g.do(plug("player"), "PUT", "/api/v1/plugin-hooks/pages", `[{"id":"all","title":"All","file":"all.html"},{"id":"own","title":"Own","file":"own.html"}]`); w.Code != http.StatusNoContent {
		t.Fatal(w.Code, w.Body)
	}
	allow := map[string]string{"all": "everyone"}
	g.h.Access = func(_, pg string) (string, bool) { return allow[pg], false }
	now := map[int64]*webserver.Caller{}
	g.h.Viewer = func(r *http.Request) func() (webserver.Caller, bool) {
		who, _ := webserver.From(r.Context())
		return func() (webserver.Caller, bool) {
			if at := now[who.UserID]; at != nil {
				return *at, true
			}
			return webserver.Caller{}, false
		}
	}
	member := &webserver.Caller{Via: "session", UserID: 5, Role: webserver.RoleMember}
	open := func(who *webserver.Caller, pg string) string {
		t.Helper()
		now[who.UserID] = who
		var out struct{ URL string }
		w := g.do(who, "POST", "/api/v1/plugin-pages/player/"+pg+"/open", "")
		if _ = json.Unmarshal(w.Body.Bytes(), &out); out.URL == "" {
			t.Fatalf("open %s: %d %s", pg, w.Code, w.Body)
		}
		return strings.TrimSuffix(out.URL, pg+".html")
	}
	load := func(what, base, file string, want bool) {
		t.Helper()
		rec := httptest.NewRecorder()
		g.mux.ServeHTTP(rec, httptest.NewRequest("GET", base+file, nil))
		got := false
		select {
		case <-asked:
			got = true
		default:
		}
		if (rec.Code == http.StatusOK) != want || got != want {
			t.Errorf("%s: %s: %d, plugin asked %v, want %v", what, file, rec.Code, got, want)
		}
	}
	mine, theirs := open(owner, "own"), open(member, "all")
	for _, f := range []string{"own.html", "all.html", "app.js", "do~stop.html"} {
		load("the owner", mine, f, true)
	}
	for _, f := range []string{"all.html", "app.js", "css/site.css", "do~stop.html"} {
		load("a member", theirs, f, true)
	}
	load("a member, the owner's page", theirs, "own.html", false)
	load("a member, the owner's page", theirs, "Own.html", false)

	allow["all"] = "admins"
	load("a member no longer let in", theirs, "app.js", false)
	allow["all"] = "everyone"
	now[5] = &webserver.Caller{Via: "session", UserID: 5, Role: webserver.RoleMember, MaxRating: "PG"}
	load("a member who got an age limit", theirs, "app.js", false)
	now[5] = member
	load("a member let in again", theirs, "app.js", true)
	now[5] = nil
	load("a member who signed out", theirs, "all.html", false)
	load("a member who signed out", theirs, "do~stop.html", false)
	load("the owner, still signed in", mine, "own.html", true)
	now[5] = member
	pages := g.h.Reg.pages["player"]
	g.h.Reg.setPages("player", nil)
	load("a plugin that has not told its pages yet", theirs, "own.html", false)
	g.h.Reg.setPages("player", pages)
	load("the plugin's pages are back", theirs, "app.js", true)
	clock := g.h.pageToks.now
	g.h.pageToks.now = func() time.Time { return clock().Add(streamLife + time.Second) }
	load("after ten minutes", mine, "own.html", false)
	g.h.pageToks.now = clock
	delete(grants, "player")
	load("a plugin without its pages", mine, "own.html", false)

	g.h.Viewer = nil
	grants["player"] = []string{"pages.add"}
	if w := g.do(owner, "POST", "/api/v1/plugin-pages/player/own/open", ""); w.Code != http.StatusNotFound {
		t.Errorf("opened with nobody to ask: %d", w.Code)
	}
}

// The app's player plays a page's video for the person who asked, nobody else;
// a link the plugin made itself still plays for anyone signed in.
func TestPlayLinkIsForWhoAsked(t *testing.T) {
	g, _ := playRig(t)
	link := func(who *webserver.Caller, path string) string {
		t.Helper()
		var out struct{ URL string }
		w := g.do(who, "POST", path, `{"file_id":7}`)
		if _ = json.Unmarshal(w.Body.Bytes(), &out); out.URL == "" {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		return out.URL
	}
	played, made := link(owner, "/api/v1/plugin-pages/player/play"), link(plug("player"), "/api/v1/plugin-hooks/stream")
	other := &webserver.Caller{Via: "session", UserID: 6, Role: webserver.RoleMember}
	for _, c := range []struct {
		name, url string
		who       *webserver.Caller
		code      int
	}{
		{"who asked", played, owner, http.StatusOK},
		{"somebody else", played, other, http.StatusNotFound},
		{"the plugin's own link", made, other, http.StatusOK},
	} {
		if w := g.do(c.who, "GET", c.url, ""); w.Code != c.code {
			t.Errorf("%s: %d, want %d", c.name, w.Code, c.code)
		}
	}
}
