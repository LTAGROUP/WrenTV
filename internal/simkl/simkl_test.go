package simkl

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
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

// Simkl takes one call at a time and one write a second, and suspends apps
// that carry on once a day's allowance is spent.
func TestCallsKeepToLimits(t *testing.T) {
	var now, most, calls atomic.Int32
	var limited atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if n := now.Add(1); n > most.Load() {
			most.Store(n)
		}
		time.Sleep(5 * time.Millisecond)
		now.Add(-1)
		if limited.Load() {
			w.Header().Set("Retry-After", "600")
			w.WriteHeader(429)
			io.WriteString(w, `{"error":"user_limit_exceeded","code":429}`)
			return
		}
		io.WriteString(w, `{}`)
	}))
	defer srv.Close()
	c := New(func() string { return "cid" }, "v1")
	c.Base, c.WriteGap = srv.URL, 40*time.Millisecond
	ctx := context.Background()
	start := time.Now()
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if err := c.AddHistory(ctx, "tok", History{}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if most.Load() != 1 || time.Since(start) < 120*time.Millisecond {
		t.Fatalf("%d at once, in %s", most.Load(), time.Since(start))
	}
	limited.Store(true)
	calls.Store(0)
	for range 3 {
		var se *StatusError
		if _, err := c.Activities(ctx, "tok"); !errors.As(err, &se) || se.Code != 429 {
			t.Fatal(err)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("asked %d times after being told to stop", calls.Load())
	}
	limited.Store(false)
	if _, err := c.Activities(ctx, "someone else"); err != nil {
		t.Fatal(err)
	}
}
