package streaming

import "testing"

func TestReadAheadFollowsReads(t *testing.T) {
	const mb = 1 << 20
	a := &readAheadState{most: 60 * mb, wake: make(chan struct{}, 1), stop: func() {}}
	at := func(what string, end, target int64) {
		t.Helper()
		if a.end != end*mb || a.target != target*mb {
			t.Fatalf("%s: from %d to %d MB, want %d to %d", what, a.end/mb, a.target/mb, end, target)
		}
	}
	a.read(0, 2*mb)          // the header
	a.read(5000*mb, 100<<10) // the index
	at("headers", 0, 0)
	a.read(100*mb, 20*mb)
	at("first segment", 120, 180)
	a.end = 180 * mb // it's all come
	a.read(120*mb, 20*mb)
	at("next segment", 180, 200)
	a.read(100*mb, 20*mb) // its audio
	at("a segment behind", 180, 200)
	a.read(3000*mb, 20*mb)
	at("seek ahead", 3020, 3080)
	a.read(500*mb, 20*mb)
	at("seek back", 520, 580)
}
