package streaming

import (
	"testing"

	"github.com/LTAGROUP/wrentv/internal/db"
)

func TestGroupOf(t *testing.T) {
	for name, want := range map[string]string{
		"Dark.S01E01.1080p.WEB-DL.DDP5.1.H.264-NTb.mkv": "ntb",
		"Dark.S01E01.1080p.WEB-DL.DDP5.1.H.264-NTb":     "ntb",
		"Heat.1995.2160p.UHD.BluRay.x265-B0MBARDiERS":   "b0mbardiers",
		"Show.S01E02.720p.HDTV.x264-AAA[rartv]":         "aaa",
		"[SubsPlease] Frieren - 05 (1080p) [ABCD].mkv":  "subsplease",
		"Heat 1995 1080p WEB-DL":                        "",
		"Heat.1995.WEB-DL.1080p.H264.mkv":               "",
		"Heat (1995)":                                   "",
		"Heat.1995.1080p.Blu-Ray":                       "",
	} {
		if got := GroupOf(name); got != want {
			t.Errorf("%q: got %q, want %q", name, got, want)
		}
	}
}

func TestLikeness(t *testing.T) {
	ref := func(key, name, q string) db.SourceRef { return db.SourceRef{Key: key, Name: name, Quality: q} }
	a := ref("k1", "Dark.S01E01.1080p.WEB-DL.H264-NTb", "1080p")
	for _, c := range []struct {
		b    db.SourceRef
		want int
	}{
		{ref("k1", "Dark.S01.1080p.WEB-DL.H264-NTb", "1080p"), LikeSame},
		{ref("k2", "Dark.S01E02.1080p.WEB-DL.H264-NTb", "1080p"), LikeExact},
		{ref("k3", "Dark.S01E02.1080p.BluRay.H264-NTb", "1080p"), LikeGroup},
		{ref("k4", "Dark.S01E02.1080p.WEB-DL.H264-XX", "1080p"), LikeType},
		{ref("k5", "Dark.S01E02.1080p.BluRay.H264-XX", "1080p"), LikeQuality},
		{ref("k6", "Dark.S01E02.2160p.WEB-DL.H265-NTb", "2160p"), 0},
	} {
		if got := Likeness(a, c.b); got != c.want {
			t.Errorf("%s: got %d, want %d", c.b.Name, got, c.want)
		}
	}
}

// A new lookup looks first for what people already watched.
func TestWantedReleasesLead(t *testing.T) {
	rel := func(hash, name string) Release { return Release{Name: name, Text: name, InfoHash: hash} }
	list := []Release{rel("a", "Dark.S01E02.1080p.BluRay-BIG"), rel("b", "Dark.S01E02.1080p.WEB-DL-NTb"), rel("c", "Dark.S01E02.1080p.WEB-DL-CC")}
	w := &wanted{same: []db.SourceRef{{Key: "c"}}, show: []db.SourceRef{{Key: "z", Name: "Dark.S01E01.1080p.WEB-DL-NTb", Quality: "1080p"}}}
	got := w.first(list)
	if got[0].InfoHash != "b" || got[1].InfoHash != "c" || got[2].InfoHash != "a" {
		t.Fatalf("order: %v", got)
	}
	if got := (*wanted)(nil).first(list); got[0].InfoHash != "a" {
		t.Fatal("with nothing remembered the order stands")
	}
}
