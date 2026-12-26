package main

import (
	"net/http"
	"net/http/cookiejar"
	"testing"
)

// TestPluginPageEndsWithTheSignIn walks the real router: a page's files carry
// no cookie, load while the person is signed in, and stop when they sign out.
func TestPluginPageEndsWithTheSignIn(t *testing.T) {
	app := startPageApp(t, nil)
	browser := func() *signedIn {
		jar, _ := cookiejar.New(nil)
		return &signedIn{t: t, base: app.srv.URL, c: &http.Client{Jar: jar}}
	}
	var in struct {
		CSRF string `json:"csrf"`
	}
	laptop, tv := browser(), browser()
	decodeJSON(t, laptop.call("POST", "/api/v1/auth/setup", `{"name":"luis","password":"long enough pass 123"}`, 201), &in)
	laptop.csrf = in.CSRF
	decodeJSON(t, tv.call("POST", "/api/v1/auth/login", `{"name":"luis","password":"long enough pass 123"}`, 200), &in)
	tv.csrf = in.CSRF
	open := func(s *signedIn) string {
		var at struct{ URL string }
		decodeJSON(t, s.call("POST", "/api/v1/plugin-pages/player/player/open", "", 200), &at)
		return at.URL
	}
	file := func(url string) int {
		resp, err := http.Get(app.srv.URL + url)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	a, b, c := open(laptop), open(laptop), open(tv)
	for _, u := range []string{a, b, c} {
		if code := file(u); code != http.StatusOK {
			t.Fatalf("an open page: %d", code)
		}
	}
	laptop.call("POST", "/api/v1/auth/logout", "", http.StatusNoContent)
	for _, u := range []string{a, b} {
		if code := file(u); code != http.StatusNotFound {
			t.Errorf("after signing out: %d", code)
		}
	}
	if code := file(c); code != http.StatusOK {
		t.Errorf("the page on another device: %d", code)
	}
}
