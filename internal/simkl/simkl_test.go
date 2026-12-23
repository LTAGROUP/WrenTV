package simkl

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A "Server apps & services" app is turned away unless its secret is sent,
// both when linking and when renewing.
func TestClientSecret(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("client_id") != "cid" || r.FormValue("client_secret") != "shh" {
			w.WriteHeader(401)
			io.WriteString(w, `{"error":"invalid_client","error_description":"Client authentication failed"}`)
			return
		}
		io.WriteString(w, `{"access_token":"tok","refresh_token":"rt","expires_in":604800}`)
	}))
	defer srv.Close()
	secret := ""
	c := New(func() string { return "cid" }, "v1")
	c.Base = srv.URL
	calls := map[string]func() (Token, error){
		"poll":    func() (Token, error) { return c.PollDevice(context.Background(), "dc") },
		"refresh": func() (Token, error) { return c.Refresh(context.Background(), "rt") },
	}
	for name, call := range calls {
		c.ClientSecret, secret = nil, ""
		if _, err := call(); !errors.Is(err, ErrClient) {
			t.Errorf("%s without a secret: %v", name, err)
		}
		c.ClientSecret = func() string { return secret }
		secret = "shh"
		if tok, err := call(); err != nil || tok.Access != "tok" {
			t.Errorf("%s with the secret: %+v %v", name, tok, err)
		}
	}
}

// Apps without a secret must not send an empty one.
func TestNoSecretParameter(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.Form.Has("client_secret") {
			t.Error("sent a client_secret")
		}
		io.WriteString(w, `{"access_token":"tok"}`)
	}))
	defer srv.Close()
	c := New(func() string { return "cid" }, "v1")
	c.Base, c.ClientSecret = srv.URL, func() string { return "" }
	if _, err := c.PollDevice(context.Background(), "dc"); err != nil {
		t.Fatal(err)
	}
}
