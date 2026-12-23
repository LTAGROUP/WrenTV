// Package netguard makes HTTP clients for addresses the owner types in. The
// local network is fine (that is where their other services live), but cloud
// metadata addresses, which hand out machine credentials, are refused.
package netguard

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"syscall"
	"time"
)

var ErrBlocked = errors.New("that address is not allowed (it belongs to the machine's own metadata service)")

var metadata = []netip.Addr{netip.MustParseAddr("fd00:ec2::254"), netip.MustParseAddr("100.100.100.200"), netip.MustParseAddr("192.0.0.192")}

// Blocked reports whether the server must not connect to a.
func Blocked(a netip.Addr) bool {
	a = a.Unmap().WithZone("")
	if a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() || a.IsMulticast() || a.IsUnspecified() {
		return true
	}
	for _, m := range metadata {
		if a == m {
			return true
		}
	}
	return false
}

// control runs on the address actually being connected to, so a name that
// resolves to a blocked address is caught too.
func control(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil || Blocked(ap.Addr()) {
		return ErrBlocked
	}
	return nil
}

// Dial connects with the same rules as Client.
func Dial(ctx context.Context, network, address string) (net.Conn, error) {
	d := net.Dialer{Timeout: 10 * time.Second, Control: control}
	return d.DialContext(ctx, network, address)
}

// Client is an HTTP client that gives up after timeout. It ignores proxy
// settings: through a proxy the address couldn't be checked.
func Client(timeout time.Duration) *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	t.DialContext = Dial
	return &http.Client{Timeout: timeout, Transport: t}
}

// CheckURL accepts a plain http or https address.
func CheckURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("enter an address starting with http:// or https://")
	}
	if a, err := netip.ParseAddr(u.Hostname()); err == nil && Blocked(a) {
		return nil, ErrBlocked
	}
	return u, nil
}
