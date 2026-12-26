package accounts

import (
	"net"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// withGateways makes readGateways answer ips for this test.
func withGateways(t *testing.T, ips ...string) {
	t.Helper()
	old := readGateways
	readGateways = func() []net.IP {
		var out []net.IP
		for _, s := range ips {
			out = append(out, net.ParseIP(s))
		}
		return out
	}
	t.Cleanup(func() { readGateways = old; resetGateways() })
	resetGateways()
}

// listHome turns the skip on with these home networks.
func listHome(t *testing.T, a *Auth, list ...string) {
	t.Helper()
	nets, err := parseLocalNets(list)
	if err != nil {
		t.Fatal(err)
	}
	a.localNets.Store(nets)
	a.skipLocal.Store(true)
}

func visit(a *Auth, peer, xff string) bool {
	r := httptest.NewRequest("GET", "/api/v1/titles", nil)
	r.RemoteAddr, r.Host = net.JoinHostPort(peer, "5000"), "192.168.1.9:6262"
	if xff != "" {
		r.Header.Set("X-Forwarded-For", xff)
	}
	return a.strictLocal(r)
}

// Home ranges cover the devices in them, and an address many devices share
// only when it is listed on its own.
func TestHomeRangesAndSharedAddresses(t *testing.T) {
	a := setup(t, Options{}).a
	for _, c := range []struct {
		gateway string
		list    []string
		peer    string
		want    bool
	}{
		{"172.18.0.1", homeRanges, "172.18.0.1", false},
		{"172.18.0.1", []string{"172.18.0.0/16"}, "172.18.0.1", false},
		{"172.18.0.1", []string{"172.18.0.0/31"}, "172.18.0.1", false},
		{"172.18.0.1", append([]string{"172.18.0.1"}, homeRanges...), "172.18.0.1", true},
		{"172.18.0.1", append([]string{"172.18.0.1/32"}, homeRanges...), "::ffff:172.18.0.1", true},
		{"172.18.0.1", homeRanges, "::ffff:172.18.0.1", false},
		{"192.168.215.1", homeRanges, "192.168.215.1", false},
		{"192.168.215.1", []string{"192.168.215.1"}, "192.168.215.1", true},
		{"10.42.0.1", homeRanges, "10.42.0.1", false},
		{"fd00:1::1", homeRanges, "fd00:1::1", false},
		{"fd00:1::1", []string{"fd00:1::1"}, "fd00:1::1", true},
		// Known by its usual address when it is not our own gateway.
		{"", homeRanges, "172.19.0.1", false},
		{"", homeRanges, "192.168.65.1", false},
		{"", homeRanges, "192.168.96.1", false},
		// Everybody else at home stays covered.
		{"10.0.2.1", homeRanges, "10.0.2.2", true},
		{"10.0.2.1", homeRanges, "10.0.2.100", true},
		{"172.18.0.1", homeRanges, "192.168.1.20", true},
		{"172.18.0.1", homeRanges, "172.18.0.7", true},
		{"192.168.1.1", homeRanges, "192.168.1.20", true},
		{"192.168.1.1", homeRanges, "10.0.0.5", true},
		{"192.168.1.1", homeRanges, "172.16.5.1", true},
		{"192.168.65.1", homeRanges, "192.168.65.2", true},
		{"192.168.1.254", homeRanges, "192.168.1.1", true},
		{"192.168.96.1", homeRanges, "192.168.96.40", true},
		{"192.168.1.1", homeRanges, "fd00:1::20", true},
	} {
		if c.gateway == "" {
			withGateways(t)
		} else {
			withGateways(t, c.gateway)
		}
		listHome(t, a, c.list...)
		if got := visit(a, c.peer, ""); got != c.want {
			t.Errorf("gateway %q, list %v, from %s: %v, want %v", c.gateway, c.list, c.peer, got, c.want)
		}
	}
}

// The same holds for the address a trusted proxy passes on.
func TestSharedAddressBehindTrustedProxy(t *testing.T) {
	withGateways(t, "192.168.215.1")
	a := setup(t, Options{TrustedProxies: []string{"192.168.215.5"}}).a
	listHome(t, a, homeRanges...)
	for from, want := range map[string]bool{"192.168.215.1": false, "172.20.0.1": false, "192.168.96.1": false, "192.168.1.20": true, "8.8.8.8": false} {
		if got := visit(a, "192.168.215.5", from); got != want {
			t.Errorf("passed on from %s: %v, want %v", from, got, want)
		}
	}
	listHome(t, a, "192.168.215.1")
	if !visit(a, "192.168.215.5", "192.168.215.1") {
		t.Error("an address listed on its own did not count behind the proxy")
	}
}

// Only a link whose other end is elsewhere is a container's own.
func TestContainerLink(t *testing.T) {
	for _, c := range []struct {
		name, own, other, kind string
		want                   bool
	}{
		{"container on a bridge", "2", "6173", "INTERFACE=eth0\nIFINDEX=2\n", true},
		{"container with its own home address", "6175", "6171", "INTERFACE=eth0\nIFINDEX=6175\n", true},
		{"newer kernels name the type", "2", "6173", "DEVTYPE=veth\nINTERFACE=eth0\n", true},
		{"network card", "3", "3", "INTERFACE=enp1s0\nIFINDEX=3\n", false},
		{"wifi", "4", "4", "DEVTYPE=wlan\nINTERFACE=wlan0\n", false},
		{"the host's VLAN", "7", "3", "DEVTYPE=vlan\nINTERFACE=enp1s0.20\n", false},
	} {
		dir := t.TempDir() + "/"
		for name, text := range map[string]string{"ifindex": c.own + "\n", "iflink": c.other + "\n", "uevent": c.kind} {
			if err := os.WriteFile(dir+name, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if got := linkElsewhere(dir); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	if linkElsewhere(t.TempDir() + "/") {
		t.Error("a link that can't be read counted as a container's")
	}
}

// Rootless Podman passes visits on from the container's own address.
func TestForwarderAddresses(t *testing.T) {
	link := containerLink
	t.Cleanup(func() { containerLink = link })
	containerLink = func(string) bool { return false }
	if got := ips(forwarderAddresses([]net.IP{net.ParseIP("10.0.2.2")})); got != "10.0.2.100" {
		t.Errorf("small private network: %s", got)
	}
	if got := ips(forwarderAddresses([]net.IP{net.ParseIP("192.168.1.1")})); got != "" {
		t.Errorf("home network: %s", got)
	}
	// On a bridge link the addresses of this machine stand in.
	containerLink = func(string) bool { return true }
	want := ""
	links, _ := net.Interfaces()
	for _, l := range links {
		addrs, _ := l.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && l.Flags&net.FlagLoopback == 0 {
				want = strings.TrimSpace(want + " " + n.IP.String())
			}
		}
	}
	if got := ips(forwarderAddresses([]net.IP{net.ParseIP("10.89.0.1")})); got != want {
		t.Errorf("bridge link: %s, want %s", got, want)
	}
}

// A failed read keeps the gateways known before.
func TestGatewaysKeptWhenReadFails(t *testing.T) {
	withGateways(t, "192.168.215.1")
	ip := net.ParseIP("192.168.215.1")
	if !ownGateway(ip) {
		t.Fatal("gateway not known")
	}
	readGateways = func() []net.IP { return nil }
	gateways.Lock()
	gateways.at = gateways.at.Add(-2 * gatewayEvery)
	gateways.Unlock()
	if !ownGateway(ip) {
		t.Error("an empty read forgot the gateway")
	}
}

// A second network has a gateway too, its first address; a network that
// holds the default gateway has no other. A second network card is no
// container network: the device at its first address is a real one.
func TestParseRouteSecondNetwork(t *testing.T) {
	link := containerLink
	t.Cleanup(func() { containerLink = link })
	containerLink = func(iface string) bool { return iface != "enp2s0" }
	in := "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\n" +
		"eth0\t00000000\t010012AC\t0003\t0\t0\t0\t00000000\t0\t0\t0\n" +
		"eth0\t000012AC\t00000000\t0001\t0\t0\t0\t0000FFFF\t0\t0\t0\n" +
		"eth1\t0060A8C0\t00000000\t0001\t0\t0\t0\t00F0FFFF\t0\t0\t0\n"
	if got := ips(parseRoute(strings.NewReader(in))); got != "172.18.0.1 192.168.96.1" {
		t.Errorf("parseRoute = %s", got)
	}
	lan := "eth0\t00000000\tFE01A8C0\t0003\t0\t0\t0\t00000000\t0\t0\t0\n" +
		"eth0\t0001A8C0\t00000000\t0001\t0\t0\t0\t00FFFFFF\t0\t0\t0\n"
	if got := ips(parseRoute(strings.NewReader(lan))); got != "192.168.1.254" {
		t.Errorf("home network: parseRoute = %s", got)
	}
	card := "enp1s0\t00000000\t0101A8C0\t0003\t0\t0\t0\t00000000\t0\t0\t0\n" +
		"enp2s0\t000A0A0A\t00000000\t0001\t0\t0\t0\t00FFFFFF\t0\t0\t0\n"
	if got := ips(parseRoute(strings.NewReader(card))); got != "192.168.1.1" {
		t.Errorf("second network card: parseRoute = %s", got)
	}
	// A home network on a second link: only its first address, never the devices.
	home := "eth0\t00000000\t010012AC\t0003\t0\t0\t0\t00000000\t0\t0\t0\n" +
		"eth1\t0000000A\t00000000\t0001\t0\t0\t0\t00FFFFFF\t0\t0\t0\n"
	if got := ips(parseRoute(strings.NewReader(home))); got != "172.18.0.1 10.0.0.1" {
		t.Errorf("home network on a second link: parseRoute = %s", got)
	}
	zero := strings.Repeat("0", 32)
	in6 := "fd000001" + strings.Repeat("0", 24) + " 40 " + zero + " 00 " + zero + " 00000100 00000001 00000000 00000001 eth0\n" +
		"fd000002" + strings.Repeat("0", 24) + " 40 " + zero + " 00 " + zero + " 00000100 00000001 00000000 00000001 eth1\n" +
		"fe80" + strings.Repeat("0", 28) + " 40 " + zero + " 00 " + zero + " 00000100 00000001 00000000 00000001 eth0\n" +
		"fd000001" + strings.Repeat("0", 23) + "5 80 " + zero + " 00 " + zero + " 00000000 00000002 00000000 80200001 lo\n" +
		"ff00" + strings.Repeat("0", 28) + " 08 " + zero + " 00 " + zero + " 00000100 00000001 00000000 00000001 eth0\n" +
		zero + " 00 " + zero + " 00 fd000001" + strings.Repeat("0", 23) + "1 00000400 00000001 00000000 00000003 eth0\n"
	if got := ips(parseRoute6(strings.NewReader(in6))); got != "fd00:1::1 fd00:2::1" {
		t.Errorf("parseRoute6 = %s", got)
	}
}

func ips(l []net.IP) string {
	var out []string
	for _, ip := range l {
		out = append(out, ip.String())
	}
	return strings.Join(out, " ")
}
