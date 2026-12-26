package accounts

import (
	"bufio"
	"encoding/hex"
	"io"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// When HolyArrs runs on a Docker bridge, a browser that opens the host's LAN
// IP shows up as the container's default gateway. With a published port so
// does every other visitor, so it counts as local only when the owner lists
// that one address (never through the Settings card, which refuses bridge
// entries). It is read from the container's own routing table.

// readGateways returns the addresses in this container's own networks that
// many devices can arrive as; tests swap it.
var readGateways = func() []net.IP {
	var out []net.IP
	if f, err := os.Open("/proc/net/route"); err == nil {
		out = append(out, parseRoute(f)...)
		f.Close()
	}
	if f, err := os.Open("/proc/net/ipv6_route"); err == nil {
		out = append(out, parseRoute6(f)...)
		f.Close()
	}
	return append(out, forwarderAddresses(out)...)
}

// containerLink says whether an interface is a container's own end of a link:
// its other end is an interface elsewhere (iflink). A network card, real or
// in a VM, has no other end; the host's VLAN links have one but name their type.
var containerLink = func(iface string) bool { return linkElsewhere("/sys/class/net/" + iface + "/") }

func linkElsewhere(dir string) bool {
	own, err := os.ReadFile(dir + "ifindex")
	other, err2 := os.ReadFile(dir + "iflink")
	kind, err3 := os.ReadFile(dir + "uevent")
	if err != nil || err2 != nil || err3 != nil || string(own) == string(other) {
		return false
	}
	return !strings.Contains(string(kind), "DEVTYPE=") || strings.Contains(string(kind), "DEVTYPE=veth")
}

// forwarderAddresses are the addresses rootless Podman's port forwarder
// passes every visit on from: the container's own. On a container link that is
// the link's address, in Podman's small private network (gateway 10.0.2.2)
// always 10.0.2.100.
func forwarderAddresses(gateways []net.IP) []net.IP {
	var out []net.IP
	if len(gateways) == 0 {
		return nil // no Linux routing table: not a container
	}
	if slices.ContainsFunc(gateways, net.IPv4(10, 0, 2, 2).Equal) {
		out = append(out, net.IPv4(10, 0, 2, 100))
	}
	links, _ := net.Interfaces()
	for _, l := range links {
		if l.Flags&net.FlagLoopback != 0 || !containerLink(l.Name) {
			continue
		}
		addrs, _ := l.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok {
				out = append(out, n.IP)
			}
		}
	}
	return out
}

// gatewayEvery is how often the gateways are read again.
const gatewayEvery = 10 * time.Second

var gateways struct {
	sync.Mutex
	ips []net.IP
	at  time.Time
}

// resetGateways forgets the cached gateways.
func resetGateways() {
	gateways.Lock()
	gateways.ips, gateways.at = nil, time.Time{}
	gateways.Unlock()
}

// ownGateway says whether ip is one of readGateways' addresses.
func ownGateway(ip net.IP) bool {
	if ip == nil {
		return false
	}
	gateways.Lock()
	if gateways.at.IsZero() || time.Since(gateways.at) > gatewayEvery {
		// A read that finds nothing keeps the ones known before.
		if ips := readGateways(); len(ips) > 0 {
			gateways.ips = ips
		}
		gateways.at = time.Now()
	}
	ips := gateways.ips
	gateways.Unlock()
	for _, g := range ips {
		if g.Equal(ip) {
			return true
		}
	}
	return false
}

// sharedAddress says whether many devices can arrive as ip: a gateway of our
// own networks, or the usual gateway of a container network we are not in (a
// proxy in its own network passes that one on).
func sharedAddress(ip net.IP) bool {
	if ownGateway(ip) {
		return true
	}
	v4 := ip.To4()
	if v4 == nil || v4[3] != 1 {
		return false
	}
	switch {
	case v4[0] == 172 && v4[1]&0xf0 == 16: // Docker's first pool, 172.17.0.0/16 and up
		return v4[2] == 0
	case v4[0] == 192 && v4[1] == 168: // its second, 192.168.0.0/20 and up, and Docker Desktop
		return v4[2]%16 == 0 || v4[2] == 65
	case v4[0] == 10: // Podman, 10.88.0.0/16 and 10.89.x.0/24
		return v4[1] == 88 && v4[2] == 0 || v4[1] == 89
	}
	return false
}

// withFirstAddresses adds the first address of every connected container
// network that holds none of the default gateways: a container's second
// network has a gateway there, but no route names it.
func withFirstAddresses(defaults []net.IP, connected []*net.IPNet) []net.IP {
	out := defaults
	for _, n := range connected {
		if slices.ContainsFunc(defaults, n.Contains) {
			continue
		}
		first := slices.Clone(n.IP)
		first[len(first)-1]++ // the network's own address is even here
		out = append(out, first)
	}
	return out
}

// parseRoute reads /proc/net/route: the gateway of each default route
// (destination and mask 0), stored as little-endian hex, and the first
// address of each other container network.
func parseRoute(r io.Reader) []net.IP {
	var out []net.IP
	var connected []*net.IPNet
	addr := func(s string) net.IP {
		b, err := hex.DecodeString(s)
		if err != nil || len(b) != 4 {
			return nil
		}
		return net.IP{b[3], b[2], b[1], b[0]}
	}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 8 {
			continue
		}
		dst, gw, mask := addr(f[1]), addr(f[2]), net.IPMask(addr(f[7]))
		if dst == nil || gw == nil || mask == nil {
			continue
		}
		ones, _ := mask.Size()
		switch {
		case ones == 0 && dst.IsUnspecified() && !gw.IsUnspecified():
			out = append(out, gw)
		case ones > 0 && ones < 31 && gw.IsUnspecified() && containerLink(f[0]):
			connected = append(connected, &net.IPNet{IP: dst, Mask: mask})
		}
	}
	return withFirstAddresses(out, connected)
}

// parseRoute6 reads /proc/net/ipv6_route the same way: the next hop of each
// default route (destination ::/0) and the first address of each other
// private container network.
func parseRoute6(r io.Reader) []net.IP {
	var out []net.IP
	var connected []*net.IPNet
	addr := func(s string) net.IP {
		b, err := hex.DecodeString(s)
		if err != nil || len(b) != net.IPv6len {
			return nil
		}
		return b
	}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 5 {
			continue
		}
		dst, gw := addr(f[0]), addr(f[4])
		ones, err := strconv.ParseUint(f[1], 16, 8)
		if dst == nil || gw == nil || err != nil {
			continue
		}
		switch {
		case ones == 0 && dst.IsUnspecified() && !gw.IsUnspecified():
			out = append(out, gw)
		case ones > 0 && ones < 127 && gw.IsUnspecified() && dst.IsPrivate() && containerLink(f[len(f)-1]):
			connected = append(connected, &net.IPNet{IP: dst, Mask: net.CIDRMask(int(ones), 128)})
		}
	}
	return withFirstAddresses(out, connected)
}
