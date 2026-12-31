package api

import (
	"slices"
	"testing"

	"github.com/LTAGROUP/wrentv/internal/db"
)

// The same video posted under several names is listed once; anything a viewer
// can tell apart stays.
func TestLookalikesAreListedOnce(t *testing.T) {
	stream := func(id string, size int64, tag string) *db.MediaFile {
		return &db.MediaFile{ID: id, StreamID: "s" + id, Size: size, Tag: tag, Width: 1920, Height: 1080, VideoCodec: "h264"}
	}
	a, b, c := stream("a", 10085952878, "Usenet · WEB-DL"), stream("b", 10085330167, "Usenet · WEB-DL"), stream("c", 10085518563, "Usenet · WEB-DL")
	a.Duration = 9496 // the only one read so far
	bigger, torrent := stream("bigger", 12545853495, "Usenet · WEB-DL"), stream("torrent", 10085952878, "Torrent · WEB-DL")
	unknown1, unknown2 := stream("u1", 0, "Usenet"), stream("u2", 0, "Usenet")
	own1, own2 := &db.MediaFile{ID: "own1", Path: "/m/a.mkv", Size: 5 << 30, Height: 1080}, &db.MediaFile{ID: "own2", Path: "/m/b.mkv", Size: 5 << 30, Height: 1080}
	files := []*db.MediaFile{own1, own2, a, bigger, b, torrent, c, unknown1, unknown2}
	for _, x := range []struct {
		keep map[string]bool
		want []string
	}{
		{nil, []string{"own1", "own2", "a", "bigger", "torrent", "u1", "u2"}},
		{map[string]bool{"c": true}, []string{"own1", "own2", "bigger", "torrent", "c", "u1", "u2"}},
		{map[string]bool{"a": true, "c": true}, []string{"own1", "own2", "a", "bigger", "torrent", "c", "u1", "u2"}},
	} {
		var got []string
		for _, f := range lookalikesOnce(files, x.keep) {
			got = append(got, f.ID)
		}
		if !slices.Equal(got, x.want) {
			t.Errorf("keeping %v: %v, want %v", x.keep, got, x.want)
		}
	}
}
