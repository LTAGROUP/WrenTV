package api

import "testing"

// Sound that didn't decode mustn't count against the video's format, which
// would convert everything like it for a week.
func TestSoundErrorIsNotTheVideo(t *testing.T) {
	sound := "MediaCodecAudioRenderer error, index=1, format=Format(null, ENG, audio/mp4, audio/mp4a-latm, mp4a.40.2, 384000, en), format_supported=YES"
	picture := "MediaCodecVideoRenderer error, index=0, format=Format(null, null, video/mp4, video/hevc, hvc1.2.4.L150.90), format_supported=NO_EXCEEDS_CAPABILITIES"
	if !decodeError(sound) || !soundError(sound) {
		t.Error("a sound failure should be a decoding one, about the sound")
	}
	if !decodeError(picture) || soundError(picture) || soundError("decoder failed") {
		t.Error("a picture failure, or one that doesn't say, counts against the video")
	}
	o := newPlayHarness(t)
	for _, c := range []struct {
		title, message string
		want           int
	}{{"Sound", sound, 0}, {"Picture", picture, 1}} {
		it := o.movie(c.title, "")
		r := o.play(o.viewer, it)
		o.want(204, o.viewer, "POST", "/api/items/"+it.ID+"/progress",
			map[string]any{"position": 0, "duration": 6000, "sessionId": r.SessionID, "error": c.message})
		n := 0
		if err := o.d.QueryRow("SELECT COUNT(*) FROM device_failures WHERE what LIKE 'video:%'").Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != c.want {
			t.Errorf("%s: %d video formats remembered, want %d", c.title, n, c.want)
		}
	}
}
