package media

import "testing"

func TestDecideDolbyVisionProfile7(t *testing.T) {
	info := &Info{
		Container: "mkv",
		Video:     []Stream{{Codec: "hevc", BitDepth: 10, PixFmt: "yuv420p10le", HDR: "DV+HDR10", DVProfile: 7, DVCompat: 6}},
		Audio:     []Stream{{Codec: "eac3", Default: true}},
	}
	iphone := ClientCaps{Engines: []string{"avplayer"}, NativeVideo: []string{"h264", "hevc"},
		NativeAudio: []string{"aac", "ac3", "eac3"}, NativeContainers: []string{"mp4", "mov"}, DolbyVision: true}

	d := Decide(info, iphone, -1)
	if d.Method != MethodRemux || !d.VideoCopy || !d.StripDolbyVision {
		t.Fatalf("AVPlayer only: want a remux of the HDR10 base layer, got %+v", d)
	}

	// Profile 7 in an mp4 still needs the remux to strip the enhancement layer.
	mp4 := *info
	mp4.Container = "mp4"
	if d := Decide(&mp4, iphone, -1); d.Method != MethodRemux || !d.StripDolbyVision {
		t.Fatalf("mp4: want remux, got %+v", d)
	}

	// mpv plays it directly, enhancement layer and all.
	mac := iphone
	mac.Engines = []string{"avplayer", "mpv"}
	if d := Decide(info, mac, -1); d.Engine != "mpv" || d.Method != MethodDirect || d.StripDolbyVision {
		t.Fatalf("with mpv: want direct play in mpv, got %+v", d)
	}

	// Profile 8 is untouched.
	p8 := *info
	p8.Video = []Stream{{Codec: "hevc", BitDepth: 10, PixFmt: "yuv420p10le", HDR: "DV+HDR10", DVProfile: 8, DVCompat: 1}}
	if d := Decide(&p8, iphone, -1); d.StripDolbyVision || d.Method != MethodRemux {
		t.Fatalf("profile 8: want a plain remux, got %+v", d)
	}
}

func TestDecideHDROnSDRDisplay(t *testing.T) {
	info := &Info{
		Container: "mkv",
		Video:     []Stream{{Codec: "hevc", BitDepth: 10, PixFmt: "yuv420p10le", HDR: "HDR10"}},
		Audio:     []Stream{{Codec: "truehd", Default: true}},
	}
	tv := ClientCaps{Engines: []string{"avplayer"}, NativeVideo: []string{"h264", "hevc"},
		NativeAudio: []string{"aac", "eac3"}, NativeContainers: []string{"mp4", "mkv"}, AudioFallback: "aac"}

	if d := Decide(info, tv, -1); d.Method != MethodRemux || !d.VideoCopy {
		t.Fatalf("HDR display: want a remux, got %+v", d)
	}
	tv.NeedsSDR = true
	if d := Decide(info, tv, -1); d.Method != MethodTranscode || d.VideoCopy {
		t.Fatalf("SDR display: want a tone-mapping transcode, got %+v", d)
	}
	// HLG is watchable on SDR displays as it is.
	hlg := *info
	hlg.Video = []Stream{{Codec: "hevc", BitDepth: 10, PixFmt: "yuv420p10le", HDR: "HLG"}}
	if d := Decide(&hlg, tv, -1); d.Method != MethodRemux {
		t.Fatalf("HLG: want a remux, got %+v", d)
	}
}

// An hev1/dvhe MP4 is remuxed to hvc1: AVPlayer plays its audio but no video.
func TestDecideHev1MP4(t *testing.T) {
	mac := ClientCaps{Engines: []string{"avplayer", "mpv"}, NativeVideo: []string{"h264", "hevc"},
		NativeAudio: []string{"aac", "ac3", "eac3"}, NativeContainers: []string{"mp4", "mov"}, DolbyVision: true, HDR: true}
	for _, tag := range []string{"hev1", "dvhe"} {
		info := &Info{
			Container: "mp4",
			Video:     []Stream{{Codec: "hevc", CodecTag: tag, BitDepth: 10, PixFmt: "yuv420p10le", HDR: "DV+HDR10", DVProfile: 8, DVCompat: 1}},
			Audio:     []Stream{{Codec: "eac3", Default: true, TypeIdx: 0}},
		}
		if d := Decide(info, mac, -1); d.Engine != "avplayer" || d.Method != MethodRemux || !d.VideoCopy || !d.AudioCopy {
			t.Fatalf("%s: want a stream-copy remux, got %+v", tag, d)
		}
	}
	hvc1 := &Info{
		Container: "mp4",
		Video:     []Stream{{Codec: "hevc", CodecTag: "hvc1", BitDepth: 10, PixFmt: "yuv420p10le"}},
		Audio:     []Stream{{Codec: "eac3", Default: true}},
	}
	if d := Decide(hvc1, mac, -1); d.Method != MethodDirect {
		t.Fatalf("hvc1: want direct play, got %+v", d)
	}
}

// What an owner reads says which of the reasons to convert it was.
func TestDecideConversionReason(t *testing.T) {
	info := &Info{Container: "mkv", Bitrate: 20_000_000, Video: []Stream{{Codec: "hevc", BitDepth: 10}}, Audio: []Stream{{Codec: "aac"}}}
	for _, c := range []struct {
		want string
		caps ClientCaps
	}{
		{"over the bitrate limit", ClientCaps{NativeVideo: []string{"hevc"}, MaxKbps: 8000}},
		{"conversion asked for", ClientCaps{NativeVideo: []string{"hevc"}, ForceTranscode: true}},
		{"no engine can play the original video: codec hevc", ClientCaps{NativeVideo: []string{"h264"}, ForceTranscode: true}},
	} {
		c.caps.Engines = []string{"avplayer"}
		if d := Decide(info, c.caps, -1); d.Method != MethodTranscode || len(d.Reasons) != 1 || d.Reasons[0] != c.want {
			t.Errorf("want %q, got %+v", c.want, d)
		}
	}
}
