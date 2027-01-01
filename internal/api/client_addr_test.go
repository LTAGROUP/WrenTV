package api

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/LTAGROUP/wrentv/internal/config"
	"github.com/LTAGROUP/wrentv/internal/direct"
)

func TestClientIP(t *testing.T) {
	for _, c := range []struct {
		name, peer, xff string
		trusted         []string
		want            string
	}{
		{"direct from the internet ignores the header", "203.0.113.5:1", "1.2.3.4", nil, "203.0.113.5"},
		{"proxy adds the real address last", "172.17.0.2:1", "1.2.3.4, 203.0.113.5", nil, "203.0.113.5"},
		{"two private proxies", "127.0.0.1:1", "203.0.113.5, 10.0.0.2", nil, "203.0.113.5"},
		{"viewer at home behind a proxy", "192.168.1.2:1", "192.168.1.50", nil, "192.168.1.50"},
		{"no header", "192.168.1.50:1", "", nil, "192.168.1.50"},
		{"garbage", "192.168.1.2:1", "1.2.3.4, nonsense", nil, "192.168.1.2"},
		{"listed proxies only: a neighbor can't forge", "192.168.1.50:1", "1.2.3.4", []string{"192.168.1.2"}, "192.168.1.50"},
		{"listed proxy", "192.168.1.2:1", "1.2.3.4, 192.168.1.50", []string{"192.168.1.2"}, "192.168.1.50"},
		{"listed public range", "198.51.100.7:1", "1.2.3.4, 203.0.113.5, 198.51.100.9", []string{"198.51.100.0/24"}, "203.0.113.5"},
		{"unreadable list trusts nobody", "192.168.1.2:1", "1.2.3.4", []string{"caddy"}, "192.168.1.2"},
		{"ipv6 with a port", "[::1]:1", "[2001:db8::5]:4433", nil, "2001:db8::5"},
	} {
		s := &Server{Cfg: &config.Config{TrustedProxies: c.trusted}}
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.peer
		if c.xff != "" {
			r.Header.Set("X-Forwarded-For", c.xff)
		}
		if got := s.clientIP(r); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}

// Made-up X-Forwarded-For values in front of the proxy's own don't buy more
// password tries.
func TestForgedAddressKeepsCooldown(t *testing.T) {
	s, _, _ := signinServer(t)
	h := s.Router()
	for i := 0; i <= throttlePairFree; i++ {
		req := httptest.NewRequest("POST", "/api/auth/login", jsonBody(`{"username":"ann","password":"wrong wrong"}`))
		req.RemoteAddr = "172.17.0.2:1"
		req.Header.Set("X-Forwarded-For", "10.9.9."+string(rune('0'+i))+", 203.0.113.5")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		want := 401
		if i == throttlePairFree {
			want = 429
		}
		if rec.Code != want {
			t.Fatalf("try %d: %d, want %d", i+1, rec.Code, want)
		}
	}
}

// Wrong local passwords, whatever the username, never hold up account sign-ins.
func TestTicketThrottleIsPerAddress(t *testing.T) {
	th := newLoginThrottle()
	for i := 0; i < 100; i++ {
		th.failed("ticket", "10.0.0.1")
	}
	if w := th.ticketWait("10.0.0.2"); w != 0 {
		t.Fatalf("a stranger's tries hold up another address: %v", w)
	}
	for i := 0; i < throttleWideFree; i++ {
		th.ticketFailed("10.0.0.3")
	}
	if th.ticketWait("10.0.0.3") == 0 {
		t.Fatal("wrong tickets from one address aren't slowed down")
	}
	if th.ticketWait("10.0.0.4") != 0 || th.wait("ticket", "10.0.0.4") == 0 {
		t.Fatal("ticket and username counts aren't separate")
	}
}

func TestRequireHTTPS(t *testing.T) {
	call := func(cfg *config.Config, peer, method, path string, secure bool) int {
		s := &Server{Cfg: cfg, Direct: direct.New(cfg, func() []string { return nil }, nil)}
		r := httptest.NewRequest(method, path, nil)
		r.RemoteAddr = peer
		if secure {
			r.TLS = &tls.ConnectionState{}
		}
		rec := httptest.NewRecorder()
		s.requireHTTPS(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) })).ServeHTTP(rec, r)
		return rec.Code
	}
	on := &config.Config{}
	on.RemoteAccess.Enabled = true
	on.Auth.Supabase.ServerID = "id"
	allow, off, unclaimed, proxied := *on, *on, *on, *on
	allow.RemoteAccess.AllowHTTP = true
	off.RemoteAccess.Enabled = false
	unclaimed.Auth.Supabase.ServerID = ""
	proxied.TrustedProxies = []string{"198.51.100.7"}
	const away, login = "198.51.100.7:1", "/api/auth/login"
	for _, c := range []struct {
		name       string
		cfg        *config.Config
		peer, path string
		secure     bool
		want       int
	}{
		{"away over HTTP", on, away, login, false, 426},
		{"away, a stream", on, away, "/stream/x/file", false, 426},
		{"away over HTTPS", on, away, login, true, 200},
		{"at home", on, "192.168.1.5:1", login, false, 200},
		{"same machine", on, "[::1]:1", login, false, 200},
		{"tailscale", on, "100.90.1.2:1", login, false, 200},
		{"health check", on, away, "/api/health", false, 200},
		{"allowed by the owner", &allow, away, login, false, 200},
		{"no remote access", &off, away, login, false, 200},
		{"not claimed yet", &unclaimed, away, login, false, 200},
		{"trusted proxy", &proxied, away, login, false, 200},
	} {
		if got := call(c.cfg, c.peer, "POST", c.path, c.secure); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}

func TestRequireHTTPSBehindProxy(t *testing.T) {
	const viewer, home = "203.0.113.9", "192.168.1.20"
	on := &config.Config{}
	on.RemoteAccess.Enabled = true
	on.Auth.Supabase.ServerID = "id"
	allow, listed := *on, *on
	allow.RemoteAccess.AllowHTTP = true
	listed.TrustedProxies = []string{"198.51.100.7"}
	type headers map[string]string
	for _, c := range []struct {
		name string
		cfg  *config.Config
		peer string
		h    headers
		want int
	}{
		{"HTTP from away", on, "192.168.1.5:1", headers{"X-Forwarded-For": viewer, "X-Forwarded-Proto": "http"}, 426},
		{"HTTP from away, same machine", on, "127.0.0.1:1", headers{"X-Forwarded-For": viewer, "X-Forwarded-Proto": "http"}, 426},
		{"HTTP from away, listed proxy", &listed, "198.51.100.7:1", headers{"X-Forwarded-For": viewer, "X-Forwarded-Proto": "http"}, 426},
		{"Forwarded header", on, "192.168.1.5:1", headers{"X-Forwarded-For": viewer, "Forwarded": `for=203.0.113.9;proto="http"`}, 426},
		{"HTTPS from away", on, "192.168.1.5:1", headers{"X-Forwarded-For": viewer, "X-Forwarded-Proto": "https"}, 200},
		{"HTTPS at the outer proxy", on, "192.168.1.5:1", headers{"X-Forwarded-For": viewer + ", 192.168.1.6", "X-Forwarded-Proto": "https, http"}, 200},
		{"Cloudflare tunnel, then nginx", on, "192.168.1.5:1", headers{"X-Forwarded-For": viewer + ", 127.0.0.1", "X-Forwarded-Proto": "http", "Cf-Visitor": `{"scheme":"https"}`}, 200},
		{"proxy doesn't say", on, "192.168.1.5:1", headers{"X-Forwarded-For": viewer}, 200},
		{"HTTP at home", on, "192.168.1.5:1", headers{"X-Forwarded-For": home, "X-Forwarded-Proto": "http"}, 200},
		{"no viewer address", on, "192.168.1.5:1", headers{"X-Forwarded-Proto": "http"}, 200},
		{"allowed by the owner", &allow, "192.168.1.5:1", headers{"X-Forwarded-For": viewer, "X-Forwarded-Proto": "http"}, 200},
		{"not a listed proxy", &listed, "192.168.1.5:1", headers{"X-Forwarded-For": viewer, "X-Forwarded-Proto": "http"}, 200},
	} {
		s := &Server{Cfg: c.cfg, Direct: direct.New(c.cfg, func() []string { return nil }, nil)}
		r := httptest.NewRequest("POST", "/api/auth/login", nil)
		r.RemoteAddr = c.peer
		for k, v := range c.h {
			r.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		s.requireHTTPS(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) })).ServeHTTP(rec, r)
		if rec.Code != c.want {
			t.Errorf("%s: %d, want %d", c.name, rec.Code, c.want)
		}
	}
}

func TestHTTPSPage(t *testing.T) {
	const remote = "https://203-0-113-7.x.wrentv.net:32500"
	for _, c := range []struct{ method, target, want string }{
		{"GET", "/library/1?a=b", remote + "/library/1?a=b"},
		{"GET", "/", remote + "/"},
		{"GET", "//evil.example/x", remote + "//evil.example/x"},
		{"GET", "/api/me", ""},
		{"GET", "/stream/abc/file.mkv", ""},
		{"POST", "/", ""},
	} {
		r := httptest.NewRequest(c.method, "/", nil)
		u, err := r.URL.Parse("http://h")
		if err != nil {
			t.Fatal(err)
		}
		r.URL = u
		r.URL.Path, r.URL.RawQuery = c.target, ""
		if c.target == "/library/1?a=b" {
			r.URL.Path, r.URL.RawQuery = "/library/1", "a=b"
		}
		if got := httpsPage(r, remote); got != c.want {
			t.Errorf("%s %s: %q, want %q", c.method, c.target, got, c.want)
		}
	}
	if httpsPage(httptest.NewRequest("GET", "/", nil), "") != "" {
		t.Error("redirected without an address")
	}
}
