package redact

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestPlain(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := l.Addr().String()
	l.Close()
	_, refused := http.Get("http://" + closed + "/x?apikey=SECRET")
	_, dialed := net.Dial("tcp", closed)

	srv := httptest.NewTLSServer(http.NotFoundHandler())
	defer srv.Close()
	srv.Config.ErrorLog = nil
	_, untrusted := http.Get(srv.URL)

	for _, c := range []struct {
		name, want string
		err        error
	}{
		{"refused", "Nothing is answering at " + closed, refused},
		{"refused without http", "Nothing is answering at " + closed, fmt.Errorf("news: %w", dialed)},
		{"unknown name", "Couldn't find nope.example", &url.Error{Op: "Get", URL: "https://nope.example/SECRET", Err: &net.DNSError{Name: "nope.example", IsNotFound: true}}},
		{"certificate", "isn't trusted", untrusted},
		{"slow", "a.example took too long", &url.Error{Op: "Get", URL: "https://a.example/SECRET", Err: context.DeadlineExceeded}},
		{"already redacted", "b.example took too long", fmt.Errorf("radarr: %w", URL(&url.Error{Op: "Get", URL: "https://b.example/SECRET", Err: context.DeadlineExceeded}))},
		{"other", "wrong login", errors.New("wrong login")},
	} {
		got := Plain(c.err)
		if !strings.Contains(got, c.want) || strings.Contains(got, "SECRET") {
			t.Errorf("%s: %q", c.name, got)
		}
	}
	if Plain(nil) != "" {
		t.Error("nil became a message")
	}
}
