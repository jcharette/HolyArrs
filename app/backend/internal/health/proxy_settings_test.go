package health

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/outbound"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/secrets"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

func proxyServer(t *testing.T, role string) (*httptest.Server, *database.Store, *secrets.Vault) {
	t.Helper()
	dir := t.TempDir()
	s, err := database.Open(dir, database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	key, _ := secrets.LoadKey(dir, "")
	v, err := secrets.Open(context.Background(), s, key)
	if err != nil {
		t.Fatal(err)
	}
	m := http.NewServeMux()
	(&ProxyHandlers{Store: s, Secrets: v}).Routes(m)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.ServeHTTP(w, r.WithContext(webserver.ContextWith(r.Context(), webserver.Caller{UserID: 1, Role: role})))
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { outbound.SetProxy(nil) })
	return srv, s, v
}

func proxyCall(t *testing.T, srv *httptest.Server, method, body string, want int) string {
	t.Helper()
	req, _ := http.NewRequest(method, srv.URL+"/api/v1/settings/proxy", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		t.Fatalf("%s: %d, want %d: %s", method, resp.StatusCode, want, b)
	}
	return string(b)
}

// route: GET /api/v1/settings/proxy
// route: PUT /api/v1/settings/proxy
func TestProxySettingsDefaultOff(t *testing.T) {
	srv, _, _ := proxyServer(t, webserver.RoleOwner)
	var got ProxyAnswer
	_ = json.Unmarshal([]byte(proxyCall(t, srv, "GET", "", 200)), &got)
	if got.Type != "" || !got.BypassLocal || got.Password != "" {
		t.Fatalf("default = %+v, want off with local bypass on", got)
	}
	if outbound.CurrentProxy() != nil {
		t.Fatal("proxy on by default")
	}
}

// testPass is a made-up proxy sign-in; mask is the stand-in the API shows.
const testPass, mask = "pa55-word", secrets.Masked

func TestProxySettingsSaveAppliesAndHidesPassword(t *testing.T) {
	srv, s, v := proxyServer(t, webserver.RoleOwner)
	body := proxyCall(t, srv, "PUT", fmt.Sprintf(`{"type":"socks5","host":"proxy.lan","port":1080,"username":"me","password":%q,"bypass":"*.home.test","bypass_local":true}`, testPass), 200)
	if strings.Contains(body, testPass) {
		t.Fatalf("answer shows the password: %s", body)
	}
	p := outbound.CurrentProxy()
	if p == nil || p.String() != "socks5://proxy.lan:1080" {
		t.Fatalf("applied %v", p)
	}
	if got := proxyCall(t, srv, "GET", "", 200); strings.Contains(got, testPass) || !strings.Contains(got, fmt.Sprintf(`"password":%q`, mask)) {
		t.Fatalf("GET = %s", got)
	}
	// The password sits in the vault, never in the settings row.
	raw, _ := database.Setting(context.Background(), s.Read(), "this_app", "proxy")
	if strings.Contains(raw, testPass) {
		t.Fatalf("settings row holds the password: %s", raw)
	}
	if pw, _ := v.Setting(context.Background(), "this_app", "proxy_password"); pw != testPass {
		t.Fatalf("vault = %q", pw)
	}
	// Sending the mask back keeps the password; a new start applies it again.
	proxyCall(t, srv, "PUT", fmt.Sprintf(`{"type":"socks5","host":"proxy.lan","port":1080,"username":"me","password":%q,"bypass_local":true}`, mask), 200)
	if pw, _ := v.Setting(context.Background(), "this_app", "proxy_password"); pw != testPass {
		t.Fatalf("mask overwrote the password: %q", pw)
	}
	outbound.SetProxy(nil)
	if err := LoadProxy(context.Background(), s, v); err != nil || outbound.CurrentProxy().String() != "socks5://proxy.lan:1080" {
		t.Fatalf("LoadProxy: %v %v", outbound.CurrentProxy(), err)
	}
	// Off turns it off and clears the password.
	proxyCall(t, srv, "PUT", `{"type":"","password":""}`, 200)
	if outbound.CurrentProxy() != nil {
		t.Fatal("still on")
	}
	if pw, _ := v.Setting(context.Background(), "this_app", "proxy_password"); pw != "" {
		t.Fatalf("password kept: %q", pw)
	}
}

func TestProxySettingsRefusesBadInput(t *testing.T) {
	srv, _, _ := proxyServer(t, webserver.RoleOwner)
	for _, b := range []string{`{"type":"ftp","host":"h","port":1}`, `{"type":"http","host":"","port":80}`, `{"type":"http","host":"h","port":0}`, `{"type":"http","host":"h","port":80,"bypass":"10.0.0.0/99"}`} {
		proxyCall(t, srv, "PUT", b, 400)
	}
	if outbound.CurrentProxy() != nil {
		t.Fatal("bad input applied")
	}
}

func TestProxySettingsOwnerOnly(t *testing.T) {
	srv, _, _ := proxyServer(t, webserver.RoleAdmin)
	proxyCall(t, srv, "PUT", `{"type":"http","host":"h","port":80}`, 403)
}

// proxyBody is a save of an HTTP proxy with a username.
func proxyBody(host string, port int, password string) string {
	return fmt.Sprintf(`{"type":"http","host":%q,"port":%d,"username":"me","password":%q}`, host, port, password)
}

// checkProxyInUse fails unless the proxy in use, sign-in included, is the
// stored one.
func checkProxyInUse(t *testing.T, s *database.Store, v *secrets.Vault) {
	t.Helper()
	pass, err := v.Setting(context.Background(), proxyGroup, proxyPasswordKey)
	if err != nil {
		t.Fatal(err)
	}
	want, err := outbound.ParseProxy(readProxy(context.Background(), s).settings(pass))
	if err != nil {
		t.Fatal(err)
	}
	if got := outbound.CurrentProxy(); !reflect.DeepEqual(got, want) {
		t.Fatalf("in use %v, stored %v, or their sign-ins differ", got, want)
	}
}

func proxyExec(t *testing.T, s *database.Store, query string) {
	t.Helper()
	if err := s.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(query)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// The saved password stays with its type, host and port; everything else may
// change without typing it again.
func TestProxyNewAddressNeedsThePasswordAgain(t *testing.T) {
	srv, s, v := proxyServer(t, webserver.RoleOwner)
	ctx := context.Background()
	for _, c := range []struct {
		name, host, body string
		want             int
		pass             string
	}{
		{"another host, mask", "proxy.lan", proxyBody("other.lan", 3128, mask), 400, testPass},
		{"another host, no password field", "proxy.lan", `{"type":"http","host":"other.lan","port":3128,"username":"me"}`, 400, testPass},
		{"another port", "proxy.lan", proxyBody("proxy.lan", 3129, mask), 400, testPass},
		{"another type", "proxy.lan", `{"type":"socks5","host":"proxy.lan","port":3128,"username":"me"}`, 400, testPass},
		{"another IPv6 address", "[fd00::1]", proxyBody("[fd00::2]", 3128, mask), 400, testPass},
		{"letter case and spaces", "proxy.lan", `{"type":" HTTP ","host":" Proxy.LAN ","port":3128,"username":"me"}`, 200, testPass},
		{"IPv6 brackets", "[fd00::1]", proxyBody("FD00::1", 3128, mask), 200, testPass},
		{"username and what skips it", "proxy.lan", `{"type":"http","host":"proxy.lan","port":3128,"username":"you","bypass":"*.home.test","bypass_local":false}`, 200, testPass},
		{"another host with a password", "proxy.lan", proxyBody("other.lan", 3128, "new-word"), 200, "new-word"},
		{"another host, password emptied", "proxy.lan", proxyBody("other.lan", 3128, ""), 200, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			proxyCall(t, srv, "PUT", proxyBody(c.host, 3128, testPass), 200)
			row, inUse := readProxy(ctx, s), outbound.CurrentProxy()
			got := proxyCall(t, srv, "PUT", c.body, c.want)
			if c.want == 400 {
				if !strings.Contains(got, "enter its password again") {
					t.Errorf("answer = %s", got)
				}
				if now := readProxy(ctx, s); !reflect.DeepEqual(now, row) || outbound.CurrentProxy() != inUse {
					t.Errorf("a refused save changed the proxy: %+v, in use %v", now, outbound.CurrentProxy())
				}
			}
			if pw, err := v.Setting(ctx, proxyGroup, proxyPasswordKey); err != nil || pw != c.pass {
				t.Errorf("password = %q %v, want %q", pw, err, c.pass)
			}
			checkProxyInUse(t, s, v)
		})
	}
}

func TestProxyWithoutSavedPasswordMovesFreely(t *testing.T) {
	srv, s, v := proxyServer(t, webserver.RoleOwner)
	proxyCall(t, srv, "PUT", `{"type":"http","host":"one.lan","port":3128}`, 200)
	proxyCall(t, srv, "PUT", `{"type":"socks5","host":"two.lan","port":1080}`, 200)
	proxyCall(t, srv, "PUT", proxyBody("three.lan", 3128, mask), 200)
	if p := outbound.CurrentProxy(); p.String() != "http://three.lan:3128" {
		t.Fatalf("in use %v", p)
	}
	checkProxyInUse(t, s, v)
}

// A saved password that can't be read stops a save that would keep it. Typing
// a new one or switching off still works.
func TestProxyPasswordThatCannotBeRead(t *testing.T) {
	srv, s, v := proxyServer(t, webserver.RoleOwner)
	ctx := context.Background()
	const spoil = "UPDATE secrets SET value = 'v1:AAAA' WHERE kind = 'setting:this_app/proxy_password'"
	proxyCall(t, srv, "PUT", proxyBody("proxy.lan", 3128, testPass), 200)
	proxyExec(t, s, spoil)
	if _, err := v.Setting(ctx, proxyGroup, proxyPasswordKey); err == nil {
		t.Fatal("the password still reads")
	}
	row, inUse := readProxy(ctx, s), outbound.CurrentProxy()
	for _, b := range []string{
		proxyBody("proxy.lan", 3128, mask),
		`{"type":"http","host":"proxy.lan","port":3128,"username":"you"}`,
		proxyBody("other.lan", 3128, mask),
	} {
		proxyCall(t, srv, "PUT", b, 500)
		if now := readProxy(ctx, s); !reflect.DeepEqual(now, row) || outbound.CurrentProxy() != inUse {
			t.Fatalf("a failed save changed the proxy: %+v, in use %v", now, outbound.CurrentProxy())
		}
	}
	proxyCall(t, srv, "PUT", proxyBody("other.lan", 3128, "new-word"), 200)
	checkProxyInUse(t, s, v)

	proxyExec(t, s, spoil)
	proxyCall(t, srv, "PUT", `{"type":""}`, 200)
	if pw, err := v.Setting(ctx, proxyGroup, proxyPasswordKey); err != nil || pw != "" || outbound.CurrentProxy() != nil {
		t.Fatalf("after off: password %q %v, in use %v", pw, err, outbound.CurrentProxy())
	}
}

// The password and the rest are saved together: when either can't be, neither
// is, and the proxy in use stays.
func TestProxySavesBothOrNeither(t *testing.T) {
	srv, s, v := proxyServer(t, webserver.RoleOwner)
	ctx := context.Background()
	proxyCall(t, srv, "PUT", proxyBody("proxy.lan", 3128, testPass), 200)
	row, inUse := readProxy(ctx, s), outbound.CurrentProxy()
	for name, on := range map[string]string{
		"settings row": "INSERT ON settings WHEN NEW.key = 'proxy'",
		"password":     "UPDATE ON secrets",
	} {
		proxyExec(t, s, "CREATE TRIGGER refuse_proxy_test BEFORE "+on+" BEGIN SELECT RAISE(ABORT, 'fixture'); END")
		proxyCall(t, srv, "PUT", proxyBody("other.lan", 3128, "new-word"), 500)
		proxyExec(t, s, "DROP TRIGGER refuse_proxy_test")
		if pw, err := v.Setting(ctx, proxyGroup, proxyPasswordKey); err != nil || pw != testPass {
			t.Errorf("%s refused: password = %q %v", name, pw, err)
		}
		if now := readProxy(ctx, s); !reflect.DeepEqual(now, row) || outbound.CurrentProxy() != inUse {
			t.Errorf("%s refused: %+v, in use %v", name, now, outbound.CurrentProxy())
		}
	}
}

// Saves at the same time never mix one proxy's password with the other's
// address, and the last one stored is the one in use.
func TestProxySavesAtTheSameTimeStayTogether(t *testing.T) {
	srv, s, v := proxyServer(t, webserver.RoleOwner)
	ctx := context.Background()
	passOf := map[string]string{"one.lan": "pass-one", "two.lan": "pass-two"}
	// Which save wins is open, so the answer's status is not looked at.
	send := func(body string) {
		req, _ := http.NewRequest("PUT", srv.URL+"/api/v1/settings/proxy", strings.NewReader(body))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Error(err)
			return
		}
		_ = resp.Body.Close()
	}
	check := func() {
		t.Helper()
		host := readProxy(ctx, s).Host
		if pw, err := v.Setting(ctx, proxyGroup, proxyPasswordKey); err != nil || pw != passOf[host] {
			t.Fatalf("%s is stored with %q %v", host, pw, err)
		}
		checkProxyInUse(t, s, v)
	}
	for range 8 {
		proxyCall(t, srv, "PUT", proxyBody("one.lan", 3128, "pass-one"), 200)
		// Hold the database, so a move to two.lan is still waiting to be
		// stored when a save that keeps one.lan's password comes in.
		held, free := make(chan struct{}), make(chan struct{})
		var wg sync.WaitGroup
		wg.Go(func() {
			if err := s.Write(ctx, func(*sql.Tx) error { close(held); <-free; return nil }); err != nil {
				t.Error(err)
			}
		})
		<-held
		wg.Go(func() { send(proxyBody("two.lan", 3128, "pass-two")) })
		time.Sleep(20 * time.Millisecond)
		wg.Go(func() { send(proxyBody("one.lan", 3128, mask)) })
		time.Sleep(20 * time.Millisecond)
		close(free)
		wg.Wait()
		check()
		for host, pass := range passOf {
			wg.Go(func() { send(proxyBody(host, 3128, pass)) })
		}
		wg.Wait()
		check()
	}
}
