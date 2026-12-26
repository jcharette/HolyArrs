package webserver

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Every answer turns off the browser features the app never uses and leaves
// alone the ones it does: copy buttons, full screen, trailers, passkeys.
func TestSecureHeadersPermissionsPolicy(t *testing.T) {
	w := httptest.NewRecorder()
	SecureHeaders(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	got := w.Header().Get("Permissions-Policy")
	for _, off := range []string{"camera=()", "geolocation=()", "microphone=()", "payment=()", "usb=()"} {
		if !strings.Contains(got, off) {
			t.Errorf("%s missing in %q", off, got)
		}
	}
	for _, used := range []string{"clipboard", "fullscreen", "autoplay", "encrypted-media", "picture-in-picture", "publickey"} {
		if strings.Contains(got, used) {
			t.Errorf("%s is used by the app, but named in %q", used, got)
		}
	}
	// It would count for every other app on the same host name too.
	if v := w.Header().Get("Strict-Transport-Security"); v != "" {
		t.Errorf("Strict-Transport-Security %q", v)
	}
}
