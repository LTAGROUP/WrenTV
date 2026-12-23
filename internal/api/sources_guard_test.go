package api

import (
	"errors"
	"testing"

	"github.com/LTAGROUP/wrentv/internal/config"
	"github.com/LTAGROUP/wrentv/internal/streaming"
)

func TestMovedXtreamNeedsPasswordAgain(t *testing.T) {
	old := config.LiveTVSource{ID: "a", Name: "TV", Kind: "xtream", URL: "http://tv.example.test:8080", Username: "u", Password: "pw"}
	in := old
	in.Password = maskedPassword
	if got, err := cleanSource(in, old); err != nil || got.Password != "pw" {
		t.Fatalf("same address: %+v, %v", got, err)
	}
	for _, moved := range []string{"http://elsewhere.example.test:8080", "http://tv.example.test:9090"} {
		in.URL = moved
		if _, err := cleanSource(in, old); err == nil {
			t.Fatalf("%s was given the saved password", moved)
		}
	}
}

// A source is found again when the change is made, not by its old index.
func TestSourceFoundAgain(t *testing.T) {
	var seen config.Config
	seen.Streaming.Indexers = []config.IndexerConfig{{Name: "One", URL: "https://one.test"}, {Name: "Two", URL: "https://two.test"}}
	ref := sourceRefs(seen)
	two := ref[0]
	for _, r := range ref {
		if r.kind == streaming.KindIndexer && r.name == "Two" {
			two = r
		}
	}
	now := seen
	now.Streaming.Indexers = seen.Streaming.Indexers[1:]
	if got, err := refIn(now, seen, two); err != nil || got.index != 0 {
		t.Fatalf("after a delete: %+v, %v", got, err)
	}
	now.Streaming.Indexers = seen.Streaming.Indexers[:1]
	if _, err := refIn(now, seen, two); !errors.Is(err, errSourceGone) {
		t.Fatalf("removed source: %v", err)
	}
}

// The mask a client was sent is not a secret typed again.
func TestMaskDoesNotFollowAMovedAddress(t *testing.T) {
	mask := maskedPassword
	to := func(s string) *string { return &s }
	var c config.Config
	c.Streaming.NewsServers = []config.NewsServerConfig{{Host: "news.one.test", Port: 563, Password: "pw"}}
	c.Streaming.Indexers = []config.IndexerConfig{{Name: "One", URL: "https://one.test/api", APIKey: "k"}}
	c.LiveTV.Sources = []config.LiveTVSource{{ID: "a", Name: "TV", Kind: "xtream", URL: "http://tv.one.test", Username: "u", Password: "pw"}}
	for kind, in := range map[string]sourceInput{
		streaming.KindUsenet:  {Host: to("news.two.test"), Password: &mask},
		streaming.KindIndexer: {URL: to("https://two.test/api"), Key: &mask},
		streaming.KindLiveTV:  {URL: to("http://tv.two.test"), Password: &mask},
	} {
		if err := putSource(&c, kind, 0, in); err == nil {
			t.Errorf("%s: the saved secret went to the new address", kind)
		}
	}
}
