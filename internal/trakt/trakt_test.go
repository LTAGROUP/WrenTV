package trakt

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// An app without a secret signs in and renews, sending none; one that has it
// still sends it.
func TestSignInWithoutSecret(t *testing.T) {
	for _, secret := range []string{"", "sec"} {
		var bodies []map[string]string
		status, reply := 200, `{"access_token":"a","refresh_token":"r","expires_in":604800}`
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var b map[string]string
			_ = json.NewDecoder(r.Body).Decode(&b)
			bodies = append(bodies, b)
			w.WriteHeader(status)
			io.WriteString(w, reply)
		}))
		defer srv.Close()
		c := New(func() string { return "cid" }, func() string { return secret }, "v1")
		c.Base = srv.URL
		if !c.Enabled() {
			t.Fatal("off without a secret")
		}
		ctx := context.Background()
		if tok, err := c.PollDevice(ctx, "dc"); err != nil || tok.Access != "a" {
			t.Fatalf("%+v %v", tok, err)
		}
		if tok, err := c.Refresh(ctx, "r"); err != nil || tok.Refresh != "r" {
			t.Fatalf("%+v %v", tok, err)
		}
		for _, b := range bodies {
			if got, sent := b["client_secret"]; got != secret || sent != (secret != "") || b["client_id"] != "cid" {
				t.Fatalf("sent %v", b)
			}
		}
		status, reply = 400, ""
		if _, err := c.PollDevice(ctx, "dc"); err != ErrPending {
			t.Fatalf("pending: %v", err)
		}
		reply = `{"error":"invalid_client"}`
		if _, err := c.PollDevice(ctx, "dc"); err == nil || err == ErrPending || !strings.Contains(err.Error(), "invalid_client") {
			t.Fatalf("a refused app: %v", err)
		}
	}
	c := New(func() string { return "cid" }, nil, "v1")
	if c.authBase() != "https://auth.trakt.tv" || c.base() != "https://api.trakt.tv" {
		t.Fatal(c.authBase(), c.base())
	}
	if New(func() string { return "" }, nil, "").Enabled() {
		t.Fatal("on without an ID")
	}
}
