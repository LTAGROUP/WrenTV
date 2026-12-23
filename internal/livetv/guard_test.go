package livetv

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/LTAGROUP/wrentv/internal/config"
	"github.com/LTAGROUP/wrentv/internal/netguard"
)

func TestMetadataAddressRefused(t *testing.T) {
	redirect := httptest.NewServer(http.RedirectHandler("http://169.254.169.254/latest/", http.StatusFound))
	defer redirect.Close()
	s := New(&config.Config{}, t.TempDir())
	for name, c := range map[string]*http.Client{"lists": s.client, "streams": streamClient} {
		for _, u := range []string{"http://169.254.169.254/latest/", redirect.URL} {
			resp, err := c.Get(u)
			if err == nil {
				resp.Body.Close()
			}
			if !errors.Is(err, netguard.ErrBlocked) {
				t.Errorf("%s %s: %v, want blocked", name, u, err)
			}
		}
	}
}

// A list that can't be fetched is reported without its address, which
// carries the login or a token.
func TestFetchErrorsHideTheAddress(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	base := srv.URL
	srv.Close()
	s := New(&config.Config{}, t.TempDir())
	_, _, err := s.Check(context.Background(), config.LiveTVSource{Kind: "m3u", URL: base + "/s3cretpath/list.m3u?token=s3crettoken"})
	if err == nil || strings.Contains(err.Error(), "s3cret") {
		t.Fatalf("err = %v", err)
	}
}
