package api

import (
	"encoding/json"
	"testing"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/media"
)

func probed(id string, w, h int, codec string, kbps int64) *db.MediaFile {
	info := media.Info{Container: "mp4", Duration: 7200, Bitrate: kbps * 1000,
		Video: []media.Stream{{Codec: codec, Width: w, Height: h, PixFmt: "yuv420p", BitDepth: 8}},
		Audio: []media.Stream{{Codec: "aac", Default: true, Channels: 2}}}
	b, _ := json.Marshal(info)
	return &db.MediaFile{ID: id, Width: w, Height: h, VideoCodec: codec, Size: kbps * 900, Probe: string(b)}
}

func TestChooseFile(t *testing.T) {
	uhd := probed("4k", 3840, 2160, "hevc", 60000)
	fhd := probed("1080", 1920, 1080, "h264", 10000)
	files := []*db.MediaFile{uhd, fhd}
	web := media.ClientCaps{Engines: []string{"avplayer"}, NativeVideo: []string{"h264"}, NativeAudio: []string{"aac"}, NativeContainers: []string{"mp4"}}

	cases := []struct {
		name string
		req  playRequest
		want string
	}{
		{"explicit version wins", playRequest{FileID: "4k", Caps: web}, "4k"},
		{"client can't decode HEVC: serve 1080p instead of transcoding", playRequest{Caps: web}, "1080"},
		{"1080p limit: serve 1080p instead of transcoding 4K", playRequest{Caps: withHEVC(web), MaxWidth: 1920}, "1080"},
		{"no limit, everything plays: best quality", playRequest{Caps: withHEVC(web)}, "4k"},
	}
	for _, c := range cases {
		if got := chooseFile(files, c.req).ID; got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}

func withHEVC(c media.ClientCaps) media.ClientCaps {
	c.NativeVideo = append([]string{"hevc"}, c.NativeVideo...)
	return c
}

func TestPreferredAudio(t *testing.T) {
	info := &media.Info{Audio: []media.Stream{
		{TypeIdx: 0, Language: "jpn", Default: true},
		{TypeIdx: 1, Language: "eng", Title: "Commentary"},
		{TypeIdx: 2, Language: "eng"},
	}}
	if got := preferredAudio(info, "en"); got != 2 {
		t.Errorf("en: got %d, want 2", got)
	}
	if got := preferredAudio(info, "ja"); got != 0 {
		t.Errorf("ja: got %d, want 0", got)
	}
	if got := preferredAudio(info, "fr"); got != -1 {
		t.Errorf("fr: got %d, want -1", got)
	}
}

func TestPreferredSubtitle(t *testing.T) {
	// The Minecraft Movie layout: a forced French default, full French and
	// English text tracks, then the same as pictures.
	info := &media.Info{Subtitles: []media.Stream{
		{TypeIdx: 0, Language: "fre", Forced: true, Default: true, TextBased: true},
		{TypeIdx: 1, Language: "fre", TextBased: true},
		{TypeIdx: 2, Language: "eng", TextBased: true},
		{TypeIdx: 3, Language: "eng", Title: "SDH"},
		{TypeIdx: 4, Language: "spa"},
	}}
	for lang, want := range map[string]int{"": -1, "en": 2, "fr": 1, "es": 4, "de": -1} {
		if got := preferredSubtitle(info, lang); got != want {
			t.Errorf("%q: got %d, want %d", lang, got, want)
		}
	}
}

func TestChooseStreamSize(t *testing.T) {
	web := withHEVC(media.ClientCaps{Engines: []string{"avplayer"}, NativeVideo: []string{"h264"}, NativeAudio: []string{"aac"}, NativeContainers: []string{"mp4"}})
	stream := func(id string, rank int, size int64) *db.MediaFile {
		return &db.MediaFile{ID: id, StreamID: id, Width: 3840, Height: 2160, StreamRank: rank, Size: size}
	}
	small, big := stream("small", 0, 10<<30), stream("big", 1, 50<<30)
	if got := chooseFile([]*db.MediaFile{small, big}, playRequest{Caps: web}).ID; got != "big" {
		t.Fatalf("got %s, want the biggest stream", got)
	}
	// Playing the smaller one once looks it over; the biggest stays the default.
	small.Probe, small.ProbedAt = probed("x", 3840, 2160, "hevc", 60000).Probe, 1
	if got := chooseFile([]*db.MediaFile{small, big}, playRequest{Caps: web}).ID; got != "big" {
		t.Fatalf("after a play: got %s, want the biggest stream", got)
	}
	if got := chooseFile([]*db.MediaFile{small, big}, playRequest{Caps: web, FileID: "small"}).ID; got != "small" {
		t.Fatalf("explicit choice: got %s", got)
	}
	// One this player can't take as it is (TrueHD here) goes after the rest.
	truehd := probed("y", 3840, 2160, "hevc", 60000)
	var info media.Info
	_ = json.Unmarshal([]byte(truehd.Probe), &info)
	info.Audio[0].Codec = "truehd"
	b, _ := json.Marshal(info)
	big.Probe, big.ProbedAt = string(b), 1
	if got := chooseFile([]*db.MediaFile{small, big}, playRequest{Caps: web}).ID; got != "small" {
		t.Fatalf("TrueHD to a player without it: got %s, want small", got)
	}
}

func TestStartingSubtitle(t *testing.T) {
	subs := []media.Stream{
		{TypeIdx: 0, Language: "eng", Forced: true},
		{TypeIdx: 1, Language: "eng"},
		{TypeIdx: 2, Language: "fra"},
		{TypeIdx: 3, Language: "fra", Title: "Forced"},
	}
	english := &media.Info{Audio: []media.Stream{{TypeIdx: 0, Language: "eng"}}, Subtitles: subs}
	japanese := &media.Info{Audio: []media.Stream{{TypeIdx: 0, Language: "jpn"}}, Subtitles: subs}
	untagged := &media.Info{Audio: []media.Stream{{TypeIdx: 0}}, Subtitles: subs}
	on := db.Prefs{AudioLanguage: "en", ForcedSubtitles: true, ForeignAudioSubtitles: true}
	off := db.Prefs{AudioLanguage: "en"}
	fr := on
	fr.SubtitleLanguage = "fr"
	cases := []struct {
		name string
		info *media.Info
		p    db.Prefs
		want int
	}{
		{"chosen language wins", english, fr, 2},
		{"forced for foreign lines", english, on, 0},
		{"nothing when both off", english, off, -1},
		{"full track for foreign audio", japanese, on, 1},
		{"untagged audio isn't foreign", untagged, on, 0},
		{"forced in the subtitle language first", english, db.Prefs{AudioLanguage: "en", SubtitleLanguage: "de", ForcedSubtitles: true}, 0},
	}
	for _, c := range cases {
		if got := startingSubtitle(c.info, c.p, 0); got != c.want {
			t.Errorf("%s: got %d, want %d", c.name, got, c.want)
		}
	}
	frForced := db.Prefs{AudioLanguage: "en", SubtitleLanguage: "fr", ForcedSubtitles: true}
	frOnly := &media.Info{Audio: english.Audio, Subtitles: []media.Stream{subs[0], subs[3]}}
	if got := startingSubtitle(frOnly, frForced, 0); got != 3 {
		t.Errorf("forced named in the title: got %d, want 3", got)
	}
}

func TestChooseFileGuessedHDR(t *testing.T) {
	dv := &db.MediaFile{ID: "dv", StreamID: "s1", Height: 2160, Width: 3840, HDR: "DV", Size: 30 << 30}
	hdr := &db.MediaFile{ID: "hdr", StreamID: "s2", Height: 2160, Width: 3840, HDR: "HDR10", Size: 20 << 30, StreamRank: 1}
	files := []*db.MediaFile{dv, hdr}
	if got := chooseFile(files, playRequest{Caps: media.ClientCaps{HDR: true}}).ID; got != "hdr" {
		t.Errorf("HDR10 TV: got %s, want the HDR10 stream over Dolby Vision only", got)
	}
	if got := chooseFile(files, playRequest{Caps: media.ClientCaps{HDR: true, DolbyVision: true}}).ID; got != "dv" {
		t.Errorf("Dolby Vision TV: got %s, want the bigger Dolby Vision stream", got)
	}
}

func TestPinnedReleaseNarrowsTheChoice(t *testing.T) {
	file, a, b := &db.MediaFile{ID: "file"}, &db.MediaFile{ID: "a", StreamID: "sa"}, &db.MediaFile{ID: "b", StreamID: "sb"}
	all, pins := []*db.MediaFile{file, a, b}, map[string]bool{"sb": true}
	ids := func(fs []*db.MediaFile) (s string) {
		for _, f := range fs {
			s += f.ID + " "
		}
		return s
	}
	for name, c := range map[string][2]string{
		"pinned wins":         {ids(preferPinned(all, pins, "")), "b "},
		"the viewer's choice": {ids(preferPinned(all, pins, "a")), "b a "},
		"asked for the pin":   {ids(preferPinned(all, pins, "b")), "b "},
		"pin not found":       {ids(preferPinned(all[:2], pins, "")), "file a "},
		"no pin":              {ids(preferPinned(all, nil, "")), "file a b "},
		"only the pin":        {ids(onlyPinned(all, pins)), "b "},
		"only, not found":     {ids(onlyPinned(all[:2], pins)), ""},
	} {
		if c[0] != c[1] {
			t.Errorf("%s: %q, want %q", name, c[0], c[1])
		}
	}
}

// The kind the owner put first plays over a bigger one of the same quality,
// but not over a better quality.
func TestChooseFollowsTheOwnersOrder(t *testing.T) {
	post := &db.MediaFile{ID: "post", StreamID: "p", Height: 1080, Width: 1920, Size: 10, Probe: ""}
	torrent := &db.MediaFile{ID: "torrent", StreamID: "t", Height: 1080, Width: 1920, Size: 99, Probe: ""}
	files := []*db.MediaFile{torrent, post}
	if f := chooseFile(files, playRequest{Caps: warmCaps, backups: map[string]bool{"t": true}}); f != post {
		t.Error("Usenet first:", f.ID)
	}
	if f := chooseFile(files, playRequest{Caps: warmCaps, backups: map[string]bool{"p": true}}); f != torrent {
		t.Error("debrid first:", f.ID)
	}
	if f := chooseFile(files, playRequest{Caps: warmCaps}); f != torrent {
		t.Error("best of either:", f.ID)
	}
	uhd := &db.MediaFile{ID: "uhd", StreamID: "u", Height: 2160, Width: 3840, Size: 50}
	if f := chooseFile([]*db.MediaFile{post, uhd}, playRequest{Caps: warmCaps, backups: map[string]bool{"u": true}}); f != uhd {
		t.Error("a better quality:", f.ID)
	}
}
