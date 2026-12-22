package tmdb

import (
	"context"
	"strings"
	"testing"
	"time"
)

// TMDB takes its key in the address; when it can't be reached, the error
// (which viewers can see) must not show it.
func TestErrorHidesKey(t *testing.T) {
	old := base
	base = "http://127.0.0.1:1"
	defer func() { base = old }()
	var out any
	err := New("SECRETKEY", "en-US", noCache{}).get(context.Background(), "/search/movie", nil, time.Hour, &out)
	if err == nil || strings.Contains(err.Error(), "SECRETKEY") {
		t.Fatalf("err = %v", err)
	}
}
