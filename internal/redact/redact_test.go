package redact

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
)

func TestURL(t *testing.T) {
	for _, u := range []string{"https://api.example.com/3/x?api_key=SECRET", "://SECRET"} {
		err := URL(&url.Error{Op: "Get", URL: u, Err: context.DeadlineExceeded})
		if strings.Contains(err.Error(), "SECRET") {
			t.Errorf("%q leaks: %v", u, err)
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%q lost its cause", u)
		}
	}
	if URL(nil) != nil {
		t.Error("nil became an error")
	}
}
