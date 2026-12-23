package netguard

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"
)

func TestBlocked(t *testing.T) {
	for _, a := range []string{"169.254.169.254", "::ffff:169.254.169.254", "fe80::1", "fd00:ec2::254", "0.0.0.0", "100.100.100.200"} {
		if !Blocked(netip.MustParseAddr(a)) {
			t.Errorf("%s should be blocked", a)
		}
	}
	for _, a := range []string{"127.0.0.1", "192.168.1.10", "10.0.0.2", "8.8.8.8", "100.101.1.1"} {
		if Blocked(netip.MustParseAddr(a)) {
			t.Errorf("%s should be allowed", a)
		}
	}
	for _, u := range []string{"http://169.254.169.254/latest", "file:///etc/passwd", "gopher://x", "nonsense"} {
		if _, err := CheckURL(u); err == nil {
			t.Errorf("CheckURL(%q) accepted", u)
		}
	}
}

func TestRedirectToMetadataIsRefused(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/latest", http.StatusFound)
	}))
	defer srv.Close()
	if resp, err := Client(5 * time.Second).Get(srv.URL); err == nil {
		resp.Body.Close()
		t.Fatal("followed a redirect to the metadata address")
	}
}
