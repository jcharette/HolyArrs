package accounts

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

// opened is the check behind a plugin page p opened, with p's own cookie; the
// page's files carry none.
func opened(t *testing.T, f *fixture, p person) func() bool {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, "/api/v1/plugin-pages/x/y/open", nil)
	for _, ck := range p.c.Jar.Cookies(mustURL(f.srv.URL)) {
		r.AddCookie(ck)
	}
	who, ok := f.a.session(httptest.NewRecorder(), r)
	if !ok {
		t.Fatal("not signed in")
	}
	ctx, done := context.WithCancel(webserver.ContextWith(context.Background(), who))
	viewer := f.a.PageViewer(r.WithContext(ctx))
	done() // the opening request is over long before the page loads its files
	return func() bool {
		now, ok := viewer()
		return ok && now.UserID == who.UserID && now.Role == who.Role
	}
}

// A plugin page keeps loading its files through the hourly cookie change and
// ends with the sign-in that opened it, not with another one of that person.
func TestPageViewerFollowsTheSignIn(t *testing.T) {
	f := gated(t, Options{})
	own := ownerOf(t, f)
	ann := join(t, f, invite(t, f, own, `{"role":"member"}`), "ann")
	tv := person{c: client(t)}
	if resp, out := call(t, tv.c, "POST", f.srv.URL+"/api/v1/auth/login", `{"name":"ann","password":"`+pw+`"}`, nil); resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode, out)
	}
	ownPage, annPage, tvPage := opened(t, f, own), opened(t, f, ann), opened(t, f, tv)
	f.clock.add(RotateEvery + time.Minute)
	for _, p := range []person{own, ann, tv} {
		if resp, _ := p.do(t, f, http.MethodGet, "/api/v1/auth/me", ""); resp.StatusCode != 200 {
			t.Fatal(resp.StatusCode)
		}
	}
	f.clock.add(rotateGrace + time.Minute)
	if !ownPage() || !annPage() || !tvPage() {
		t.Fatal("a page ended at the hourly cookie change")
	}
	if resp, _ := ann.do(t, f, http.MethodPost, "/api/v1/auth/logout", ""); resp.StatusCode != http.StatusNoContent {
		t.Fatal(resp.StatusCode)
	}
	if annPage() {
		t.Error("the page goes on after signing out")
	}
	if !ownPage() || !tvPage() {
		t.Error("signing out in one browser ended a page in another")
	}
	if resp, out := own.do(t, f, http.MethodPut, fmt.Sprintf("/api/v1/users/%d", userID(t, f, "ann")), `{"state":"disabled"}`); resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode, out)
	}
	if tvPage() {
		t.Error("the page goes on for an account that was turned off")
	}
}
