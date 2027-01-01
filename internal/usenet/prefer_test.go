package usenet

import (
	"context"
	"testing"
)

// A post the first server has none of is asked of the one that has it first
// from then on: each refusal can take half a second.
func TestAsksServerThatHasPostFirst(t *testing.T) {
	first, second := newFakeServer(t), newFakeServer(t)
	video := append([]byte{0x1a, 0x45, 0xdf, 0xa3}, randomBytes(400_000, 5)...)
	nzb := &NZB{Files: []NZBFile{second.post("Movie.2020.1080p.mkv", video, 10000, `"Movie.2020.1080p.mkv" yEnc`)}}
	pool := NewPool([]Server{first.server(4, false), second.server(4, false)})
	defer pool.Close()
	ctx := context.Background()
	check := func() {
		t.Helper()
		if ok, err := Alive(ctx, pool, nzb, nil, 24); !ok || err != nil {
			t.Fatalf("alive = %v, %v; want true", ok, err)
		}
	}
	check()
	// Each lane's first article at most: the rest go to the one that has it.
	n := first.stats.Load()
	if n == 0 || n > 3 {
		t.Fatalf("first server asked about %d articles, want 1 to 3", n)
	}
	check()
	if again := first.stats.Load(); again != n {
		t.Fatalf("first server asked about %d more articles, want none", again-n)
	}
	// Another post still starts with the first server.
	if got := pool.order(forPost(ctx, "other"), 1)[0]; got != pool.servers[0] {
		t.Fatal("another post's order changed")
	}
	pool.Forget()
	if got := pool.order(forPost(ctx, nzb.Files[0].Segments[0].ID), 1)[0]; got != pool.servers[0] {
		t.Fatal("the order outlived Forget")
	}
}

// Going last isn't going missing: gone from the server that had it, a post
// is still asked of the first. And a server with some of a post keeps its place.
func TestOrderNeverSkips(t *testing.T) {
	first, second := newFakeServer(t), newFakeServer(t)
	pool := NewPool([]Server{first.server(2, false), second.server(2, false)})
	defer pool.Close()
	ctx := forPost(context.Background(), "p")
	pool.answered(ctx, pool.servers[0], false, bodyMisses)
	if pool.order(ctx, bodyMisses)[0] != pool.servers[1] {
		t.Fatal("the server without the post still goes first")
	}
	first.mu.Lock()
	first.articles["a@test"] = []byte("x")
	first.mu.Unlock()
	if ok, err := pool.Stat(ctx, []string{"a@test"}); !ok || err != nil {
		t.Fatalf("stat = %v, %v; want the first server's found", ok, err)
	}
	if pool.order(ctx, 1)[0] != pool.servers[0] {
		t.Fatal("a server that has some of the post should keep its place")
	}
}
