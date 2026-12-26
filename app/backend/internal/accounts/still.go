package accounts

import (
	"context"
	"net/http"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

type familyKey struct{}

// WithSessionFamily notes, for a request that stays open (/live), which
// session family its cookie belongs to. The cookie it holds is replaced
// every hour while the browser goes on with a new one of the same family;
// Still follows that family, so a working sign-in keeps its stream.
func (a *Auth) WithSessionFamily(r *http.Request) *http.Request {
	ck, err := sessionCookie(r)
	if err != nil || ck.Value == "" {
		return r
	}
	family, err := sessionFamily(r.Context(), a.s.Read(), sum(ck.Value))
	if err != nil || family == "" {
		return r
	}
	return r.WithContext(context.WithValue(r.Context(), familyKey{}, family))
}

// PageViewer remembers who opens a plugin page with r. A page's own files come
// without a cookie (its frame is sandboxed), so each of them asks here whether
// that person is still signed in and who they are now.
func (a *Auth) PageViewer(r *http.Request) func() (webserver.Caller, bool) {
	open := a.WithSessionFamily(r.Clone(context.WithoutCancel(r.Context())))
	open.Body = http.NoBody
	return func() (webserver.Caller, bool) {
		who, ok := a.Still(open)
		if !ok || who.MustTwoFactor || !routeScopeOK(who, "POST /api/v1/plugin-pages/{plugin}/{page}/open") {
			return webserver.Caller{}, false
		}
		return who, true
	}
}

// Still reads again who signed in the request r, without touching the
// session. A long-lived stream (/live) asks it now and then, so a sign-out,
// an ended session, a disabled account or changed rights reach a stream
// that is already open. ok is false when that sign-in no longer works.
func (a *Auth) Still(r *http.Request) (webserver.Caller, bool) {
	who, ok := webserver.From(r.Context())
	if !ok {
		return webserver.Caller{}, false
	}
	switch who.Via {
	case "session":
		ck, err := sessionCookie(r)
		if err != nil || ck.Value == "" {
			return webserver.Caller{}, false
		}
		var fresh webserver.Caller
		// The newest session of the family the stream opened with, else the
		// presented one. Signing out, ending sessions or disabling the
		// account removes the whole family, so nothing is found then.
		family, _ := r.Context().Value(familyKey{}).(string)
		perms, seen, expires, err := sessionStill(r.Context(), a.s.Read(), sum(ck.Value), family, &fresh)
		if err != nil {
			return webserver.Caller{}, false
		}
		now := a.now()
		if !now.Before(parseTime(expires)) || now.Sub(parseTime(seen)) > IdleTimeout {
			return webserver.Caller{}, false
		}
		a.fill(&fresh, perms)
		fresh.Via = "session"
		return fresh, true
	case "api_key":
		who, ok := a.checkKey(r.Context(), requestKey(r))
		return who, ok && (!bearerOffAI(r) || isApp(who))
	case "local_network":
		if !a.strictLocal(r) {
			return webserver.Caller{}, false
		}
		fresh, _, ok := a.localCaller(r.Context())
		if !ok || fresh.UserID != who.UserID {
			return webserver.Caller{}, false
		}
		fresh.CSRF = who.CSRF
		return fresh, true
	}
	return who, true
}
