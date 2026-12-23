package streaming

import (
	"net/http"
	"net/netip"

	"github.com/LTAGROUP/wrentv/internal/netguard"
)

// guarded keeps a transport from reaching the machine's metadata service,
// redirects included; the local network stays open. Through a proxy
// (HTTP_PROXY, HTTPS_PROXY) only the proxy's own address can be checked, so
// there a name that resolves to a blocked address isn't caught: only an
// address written out is refused.
func guarded(t *http.Transport) http.RoundTripper {
	t.DialContext = netguard.Dial
	t.ForceAttemptHTTP2 = true // setting a dialer would otherwise turn it off
	return noMetadata{t}
}

type noMetadata struct{ *http.Transport }

func (n noMetadata) RoundTrip(r *http.Request) (*http.Response, error) {
	if a, err := netip.ParseAddr(r.URL.Hostname()); err == nil && netguard.Blocked(a) {
		if r.Body != nil {
			r.Body.Close()
		}
		return nil, netguard.ErrBlocked
	}
	return n.Transport.RoundTrip(r)
}
