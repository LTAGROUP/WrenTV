package livetv

import (
	"strings"
	"testing"
)

// Only web addresses become channels: a playlist must not be able to point
// ffmpeg at the server's own files.
func TestPlaylistKeepsWebAddressesOnly(t *testing.T) {
	var b strings.Builder
	b.WriteString("#EXTM3U\n")
	for _, u := range []string{"http://a.example/1", "HTTPS://a.example/2.m3u8", "file:///config/wrentv.yaml", "/config/x.ts",
		"concat:/a|/b", "udp://239.0.0.1:1234", "-i", "http:///nohost"} {
		b.WriteString("#EXTINF:-1," + u + "\n" + u + "\n")
	}
	pl, err := ParseM3U(strings.NewReader(b.String()), "s")
	if err != nil {
		t.Fatal(err)
	}
	if len(pl.Channels) != 2 || pl.Channels[0].URL != "http://a.example/1" || pl.Channels[1].URL != "HTTPS://a.example/2.m3u8" {
		for _, c := range pl.Channels {
			t.Log(c.URL)
		}
		t.Fatalf("%d channels, want the 2 web ones", len(pl.Channels))
	}
}
