package accounts

import (
	"net"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

// The settings answer says which address HolyArrs sees for this browser and
// which listed addresses many devices share.
func TestLocalNetSettingsShowAddressAndGateways(t *testing.T) {
	f := gated(t, Options{})
	own := ownerOf(t, f)
	if resp, out := own.do(t, f, "PUT", "/api/v1/auth/settings", `{"local_networks":["172.17.0.1","192.168.1.0/24"]}`); resp.StatusCode != 200 {
		t.Fatalf("save: %d %s", resp.StatusCode, out)
	}
	_, out := own.do(t, f, "GET", "/api/v1/auth/settings", "")
	var v struct {
		Seen     string   `json:"seen_address"`
		Gateways []string `json:"gateway_networks"`
	}
	jsonOf(t, out, &v)
	if v.Seen != "127.0.0.1" {
		t.Errorf("seen_address %q in %s", v.Seen, out)
	}
	if !reflect.DeepEqual(v.Gateways, []string{"172.17.0.1/32"}) {
		t.Errorf("gateway_networks %v in %s", v.Gateways, out)
	}
	if strings.Contains(out, `"gateway_networks":null`) {
		t.Errorf("null list: %s", out)
	}
}

// Only a shared address listed on its own is named. Ranges never are: they
// do not cover such an address.
func TestGatewayNets(t *testing.T) {
	withGateways(t, "192.168.215.1")
	list := []string{"172.17.0.1/32", "172.18.0.1", "10.88.0.1/32", "10.89.3.1/32", "192.168.65.1", "192.168.215.1/32"}
	if got := gatewayNets(list); !reflect.DeepEqual(got, list) {
		t.Errorf("gatewayNets = %v, want %v", got, list)
	}
	fine := []string{"192.168.1.0/24", "172.16.0.0/12", "172.17.0.0/16", "172.16.0.0/24", "10.0.2.0/24", "192.168.65.0/24", "192.168.215.0/24", "192.168.65.40", "10.89.0.7", "junk", "fe80::/10"}
	if got := gatewayNets(fine); len(got) != 0 {
		t.Errorf("gatewayNets = %v, want none", got)
	}
}

// Behind a proxy that is not trusted the skip never applies, so the card
// shows no address and says the proxy is not trusted.
func TestSeenAddressUntrustedProxy(t *testing.T) {
	_, p, _ := net.ParseCIDR("10.10.0.0/16")
	a := &Auth{proxies: []*net.IPNet{p}}
	for _, c := range []struct {
		remote string
		hdr    map[string]string
		seen   string
		bad    bool
	}{
		{"192.168.1.5:1234", nil, "192.168.1.5", false},
		{"172.18.0.5:1234", map[string]string{"X-Forwarded-For": "192.168.1.5"}, "", true},
		{"172.18.0.5:1234", map[string]string{"X-Real-IP": "192.168.1.5"}, "", true},
		{"10.10.0.2:1234", map[string]string{"Forwarded": "for=192.168.1.5"}, "", true},
		{"10.10.0.2:1234", map[string]string{"X-Forwarded-For": "1.2.3.4, 192.168.1.5"}, "192.168.1.5", false},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		for k, v := range c.hdr {
			r.Header.Set(k, v)
		}
		seen, bad := a.seenAddress(r)
		if seen != c.seen || bad != c.bad {
			t.Errorf("%s %v: got %q %v, want %q %v", c.remote, c.hdr, seen, bad, c.seen, c.bad)
		}
	}
}
