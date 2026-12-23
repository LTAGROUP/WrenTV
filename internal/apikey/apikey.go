// Package apikey makes named API keys and decides what each scope may call.
package apikey

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"path"
	"strings"
)

// Prefix starts every key, so one is easy to recognise and to redact.
const Prefix = "wtvk_"

// Scopes.
const (
	Read = "read" // looking at libraries and how the server is doing
	Full = "full" // the admin API, except what could take the server over
)

func ValidScope(s string) bool { return s == Read || s == Full }

// Generate makes a key. The secret is shown once; only hash is stored, and
// shown is enough of it to tell keys apart.
func Generate() (secret, shown, hash string) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	secret = Prefix + base64.RawURLEncoding.EncodeToString(b)
	return secret, secret[:len(Prefix)+4], Hash(secret)
}

// Hash is what a key is stored and looked up as. The keys are long and
// random, so a plain hash is enough.
func Hash(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// FromRequest is the API key a request presents in a header, or "". Keys in
// the address are not accepted: addresses end up in logs.
func FromRequest(r *http.Request) string {
	if k := r.Header.Get("X-Api-Key"); strings.HasPrefix(k, Prefix) {
		return k
	}
	if h, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		if h = strings.TrimSpace(h); strings.HasPrefix(h, Prefix) {
			return h
		}
	}
	return ""
}

// What a read key may GET. A * is any one part of the path. Anything not
// listed, including routes added later, is refused.
var readable = []string{
	"/api/libraries", "/api/libraries/*/items", "/api/libraries/*/rows",
	"/api/items/*", "/api/items/*/children", "/api/items/*/extras", "/api/items/*/collections",
	"/api/search", "/api/home", "/api/calendar", "/api/genres", "/api/genres/items",
	"/api/collections", "/api/collections/*", "/api/hubs", "/api/hubs/*",
	"/api/admin/status", "/api/admin/health", "/api/admin/overview", "/api/admin/stats", "/api/admin/history",
	"/api/admin/activity", "/api/admin/system", "/api/admin/viewers", "/api/admin/viewers/*",
	"/api/admin/problems", "/api/admin/problems/*", "/api/admin/events", "/api/admin/maintenance",
	"/api/admin/integrations/overview",
}

// What a full key may reach at all, by how the path starts.
var administrable = []string{"/api/admin", "/api/libraries", "/api/collections", "/api/hubs", "/api/hub-categories", "/api/items"}

// What no key may touch: who can sign in, the keys themselves, copies of
// the database, and stopping the server.
var forbidden = []string{"/api/admin/apikeys", "/api/admin/backups", "/api/admin/restart", "/api/admin/users", "/api/users", "/api/me"}

func under(p, root string) bool { return p == root || strings.HasPrefix(p, root+"/") }

// What a viewer does with an item: keys aren't viewers.
var viewerActions = []string{"download", "progress", "watched", "watchlist", "play", "subtitles"}

// Allowed says whether a key of a scope may make this request.
func Allowed(scope string, r *http.Request) bool {
	p := r.URL.Path
	// The router matches the raw path when there is one; refuse anything
	// that could be read two ways.
	if r.URL.RawPath != "" || p != path.Clean(p) {
		return false
	}
	for _, f := range forbidden {
		if under(p, f) {
			return false
		}
	}
	get := r.Method == http.MethodGet || r.Method == http.MethodHead
	for _, pattern := range readable {
		if ok, _ := path.Match(pattern, p); ok && get {
			return true
		}
	}
	if scope != Full {
		return false
	}
	if parts := strings.Split(p, "/"); len(parts) > 4 && parts[2] == "items" {
		for _, a := range viewerActions {
			if parts[4] == a {
				return false
			}
		}
	}
	for _, root := range administrable {
		if under(p, root) {
			return true
		}
	}
	return false
}
