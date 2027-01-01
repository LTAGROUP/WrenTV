package api

import (
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
)

// peerAddr is the address on the other end of the connection.
func peerAddr(r *http.Request) (netip.Addr, bool) {
	return parseHop(r.RemoteAddr)
}

// parseHop reads an address with or without a port.
func parseHop(s string) (netip.Addr, bool) {
	s = strings.TrimSpace(s)
	if a, err := netip.ParseAddr(s); err == nil {
		return a.Unmap().WithZone(""), true
	}
	if ap, err := netip.ParseAddrPort(s); err == nil {
		return ap.Addr().Unmap().WithZone(""), true
	}
	return netip.Addr{}, false
}

// trustedProxy says whether a's forwarding headers are believed: it is one
// of the configured trusted_proxies or, when none are, on this machine or a
// private network.
func (s *Server) trustedProxy(a netip.Addr) bool {
	var list []string
	if s.Cfg != nil {
		list = s.Cfg.Snapshot().TrustedProxies
	}
	if len(list) == 0 {
		return a.IsLoopback() || a.IsPrivate()
	}
	for _, p := range list {
		if pre, ok := parseProxy(p); ok && pre.Contains(a) {
			return true
		}
	}
	return false
}

func parseProxy(s string) (netip.Prefix, bool) {
	s = strings.TrimSpace(s)
	if p, err := netip.ParsePrefix(s); err == nil {
		return p.Masked(), true
	}
	if a, err := netip.ParseAddr(s); err == nil {
		a = a.Unmap()
		return netip.PrefixFrom(a, a.BitLen()), true
	}
	return netip.Prefix{}, false
}

// clientIP is the viewer's address, for display and for counting sign-in
// attempts. Each proxy adds the address it was called from to the end of
// X-Forwarded-For, so the list is read from the end and only as far as
// proxies that are trusted: anything before that is the viewer's own word.
func (s *Server) clientIP(r *http.Request) string {
	a, ok := peerAddr(r)
	if !ok {
		return r.RemoteAddr
	}
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(hops) - 1; i >= 0 && s.trustedProxy(a); i-- {
		h, ok := parseHop(hops[i])
		if !ok {
			break
		}
		a = h
	}
	return a.String()
}

// cgnat is the range Tailscale and similar private networks use.
var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// onOwnNetwork says whether a is on a network this server is part of. Home
// devices often have public IPv6 addresses, so those are compared with the
// server's own.
func onOwnNetwork(a netip.Addr) bool {
	if a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() || cgnat.Contains(a) {
		return true
	}
	if !a.Is6() {
		return false
	}
	addrs, _ := net.InterfaceAddrs()
	for _, x := range addrs {
		if n, ok := x.(*net.IPNet); ok && n.IP.To4() == nil && n.Contains(a.AsSlice()) {
			return true
		}
	}
	return false
}

// requireHTTPS refuses unencrypted connections from outside the local
// network, where passwords and sign-ins could be read on the way. It applies
// once the server has remote access, and with it an HTTPS address. A trusted
// reverse proxy may use HTTP, unless it says its viewer did too.
func (s *Server) requireHTTPS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS != nil || r.URL.Path == "/api/health" || !s.httpsRequired() {
			next.ServeHTTP(w, r)
			return
		}
		if a, ok := peerAddr(r); ok && (onOwnNetwork(a) || s.trustedProxy(a)) {
			if !s.proxiedHTTP(r, a) {
				next.ServeHTTP(w, r)
				return
			}
			proxyHTTPWarning.Do(func() {
				slog.Warn("refused a viewer whose reverse proxy says they connected without HTTPS; set up HTTPS on the proxy, or set remote_access.allow_http", "proxy", a.String())
			})
		}
		w.Header().Set("Cache-Control", "no-store")
		if u := httpsPage(r, s.Direct.Status().RemoteURL); u != "" {
			http.Redirect(w, r, u, http.StatusTemporaryRedirect)
			return
		}
		writeErr(w, http.StatusUpgradeRequired,
			"this server only accepts HTTPS from outside its own network; sign in to the Wren TV app or watch.wrentv.com to use its secure address")
	})
}

// proxyHTTPWarning keeps the log to one line: a player retries many times.
var proxyHTTPWarning sync.Once

// proxiedHTTP says whether a request passed on by the trusted proxy at peer
// came from outside the local network without HTTPS. A proxy that doesn't say
// how its viewer connected gets the benefit of the doubt. So does a chain
// where any proxy saw HTTPS: one behind another (nginx behind Cloudflare's
// tunnel) only knows about its own plain hop. A viewer who makes these headers
// up only exposes their own connection.
func (s *Server) proxiedHTTP(r *http.Request, peer netip.Addr) bool {
	if !s.trustedProxy(peer) {
		return false
	}
	h := r.Header
	protos := strings.ToLower(strings.Join(append(h.Values("X-Forwarded-Proto"), h.Values("X-Forwarded-Scheme")...), ","))
	forwarded := strings.ToLower(strings.ReplaceAll(strings.Join(h.Values("Forwarded"), ","), `"`, ""))
	if strings.Contains(protos, "https") || strings.Contains(forwarded, "proto=https") ||
		strings.EqualFold(h.Get("X-Forwarded-Ssl"), "on") ||
		strings.Contains(strings.ToLower(h.Get("Cf-Visitor")), `"https"`) {
		return false
	}
	if !strings.Contains(protos, "http") && !strings.Contains(forwarded, "proto=http") {
		return false
	}
	viewer, ok := parseHop(s.clientIP(r))
	// Without the viewer's address this is the proxy's own, which is at home.
	return ok && !onOwnNetwork(viewer)
}

func (s *Server) httpsRequired() bool {
	if s.Direct == nil || s.Cfg == nil {
		return false
	}
	c := s.Cfg.Snapshot()
	return c.RemoteAccess.Enabled && !c.RemoteAccess.AllowHTTP && c.Auth.Supabase.ServerID != ""
}

// httpsPage is where a web page asked for over HTTP is on the secure address,
// or "" for anything else (by then a request has already sent its secrets).
func httpsPage(r *http.Request, remote string) string {
	if remote == "" || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		return ""
	}
	p := r.URL.EscapedPath()
	for _, pre := range []string{"/api/", "/stream/", "/live/", "/download/", "/internal/"} {
		if strings.HasPrefix(p, pre) {
			return ""
		}
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	if r.URL.RawQuery != "" {
		p += "?" + r.URL.RawQuery
	}
	return strings.TrimSuffix(remote, "/") + p
}

// checkProxies warns about trusted_proxies entries that can't be read.
func (s *Server) checkProxies() {
	if s.Cfg == nil {
		return
	}
	for _, p := range s.Cfg.Snapshot().TrustedProxies {
		if _, ok := parseProxy(p); !ok {
			slog.Warn("trusted_proxies: not an address or CIDR range; ignored", "value", p)
		}
	}
}
