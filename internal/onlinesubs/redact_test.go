package onlinesubs

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

// SubDL takes its key in the address; a failed search must not show it.
func TestSubDLErrorHidesKey(t *testing.T) {
	old := subDLBase
	subDLBase = "http://127.0.0.1:1"
	defer func() { subDLBase = old }()
	_, err := (&subDL{key: "SECRETKEY", http: http.DefaultClient}).search(context.Background(), Query{IMDBID: "tt1"})
	if err == nil || strings.Contains(err.Error(), "SECRETKEY") {
		t.Fatalf("err = %v", err)
	}
}
