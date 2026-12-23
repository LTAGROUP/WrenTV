package apikey

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGenerate(t *testing.T) {
	a, shown, hash := Generate()
	b, _, _ := Generate()
	if a == b || !strings.HasPrefix(a, Prefix) || len(a) < 45 || !strings.HasPrefix(a, shown) || hash != Hash(a) || strings.Contains(hash, a) {
		t.Fatal(a, shown, hash)
	}
}

func TestAllowed(t *testing.T) {
	for _, c := range []struct {
		method, path string
		read, full   bool
	}{
		{"GET", "/api/libraries", true, true},
		{"GET", "/api/items/abc", true, true},
		{"HEAD", "/api/admin/health", true, true},
		{"GET", "/api/admin/settings", false, true},
		{"PATCH", "/api/admin/settings", false, true},
		{"GET", "/api/admin/logs", false, true},
		{"GET", "/api/admin/support", false, true},
		{"GET", "/api/admin/notifications", false, true},
		{"GET", "/api/admin/integrations", false, true},
		{"GET", "/api/admin/backups", false, false},
		{"GET", "/api/admin/backups/x.zip/download", false, false},
		{"POST", "/api/admin/backups", false, false},
		{"GET", "/api/admin/apikeys", false, false},
		{"POST", "/api/admin/apikeys", false, false},
		{"DELETE", "/api/admin/apikeys/1", false, false},
		{"POST", "/api/admin/restart", false, false},
		{"GET", "/api/users", false, false},
		{"POST", "/api/users", false, false},
		{"PATCH", "/api/users/1", false, false},
		{"GET", "/api/me", false, false},
		{"POST", "/api/pair/ABC/approve", false, false},
		{"POST", "/api/items/1/play", false, false},
		{"POST", "/api/items/1/progress", false, false},
		{"POST", "/api/libraries/1/scan", false, true},
		{"DELETE", "/api/libraries/1", false, true},
		{"POST", "/api/libraries", false, true},
		{"GET", "/api/items/1/streams", false, true},
		{"GET", "/api/admin/../users", false, false},
		{"GET", "/api/admin//backups", false, false},
		{"GET", "/api/libraries/", false, false},
		{"GET", "/api/items/a%2Fb", false, false},
		{"GET", "/api/admin/%62ackups", false, false},
		{"GET", "/api/adminx", false, false},
		{"DELETE", "/api/sessions/1", false, false},
	} {
		r := httptest.NewRequest(c.method, c.path, nil)
		if got := Allowed(Read, r); got != c.read {
			t.Errorf("read %s %s = %v", c.method, c.path, got)
		}
		if got := Allowed(Full, r); got != c.full {
			t.Errorf("full %s %s = %v", c.method, c.path, got)
		}
	}
}

func TestFromRequest(t *testing.T) {
	r := httptest.NewRequest("GET", "/api/libraries?token=wtvk_query", nil)
	if FromRequest(r) != "" {
		t.Fatal("a key in the address was accepted")
	}
	r.Header.Set("Authorization", "Bearer eyJsomething")
	if FromRequest(r) != "" {
		t.Fatal("a sign-in taken for a key")
	}
	r.Header.Set("Authorization", "Bearer wtvk_abc")
	if FromRequest(r) != "wtvk_abc" {
		t.Fatal("bearer")
	}
	r.Header.Set("X-Api-Key", "wtvk_def")
	if FromRequest(r) != "wtvk_def" {
		t.Fatal("header")
	}
}
