package api

import (
	"strconv"
	"testing"
)

func TestPlayLogCountsEachHandedSessionOnce(t *testing.T) {
	s := &Server{}
	claim := func(u string) bool { return s.plays().claimFailure(u, "film", "f1", 6) }
	if claim("ann") {
		t.Fatal("a file never handed out was reported")
	}
	s.plays().handed("ann", "s1", "f1")
	if claim("bob") {
		t.Fatal("another viewer reported ann's play")
	}
	if !claim("ann") {
		t.Fatal("ann's own failure wasn't counted")
	}
	if claim("ann") {
		t.Fatal("the same play was counted twice")
	}
	s.plays().handed("ann", "s2", "f1")
	if !claim("ann") {
		t.Fatal("a new play couldn't be reported")
	}
}

func TestPlayLogLimitsSwitchesPerTitle(t *testing.T) {
	s := &Server{}
	for i := range 8 {
		f := "f" + strconv.Itoa(i)
		s.plays().handed("ann", "s"+f, f)
		if got := s.plays().claimFailure("ann", "film", f, 6); got != (i < 6) {
			t.Fatalf("report %d counted=%v", i+1, got)
		}
	}
	s.plays().handed("ann", "x", "g")
	if !s.plays().claimFailure("ann", "other", "g", 6) {
		t.Fatal("another title was limited too")
	}
}
