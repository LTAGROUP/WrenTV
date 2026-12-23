package stream

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/LTAGROUP/wrentv/internal/media"
)

// The routes a transcode can take, best first. Each failure moves a session
// down to one with less of the GPU in it.
const (
	routeHardware = iota // decoded and encoded on the GPU
	routeEncode          // decoded in software, encoded on the GPU
	routeSoftware        // neither
)

// outputSize is the picture a source is scaled to under a width limit.
func outputSize(w, h, maxWidth int) (int, int) {
	if maxWidth > 0 && w > maxWidth {
		return maxWidth, int(float64(h)*float64(maxWidth)/float64(w)/2+0.5) * 2
	}
	return w, h
}

// encodeRate is the sample rate re-encoded audio is made at, fixed for the
// session so a swapped source gives the same kind of track.
func encodeRate(a *media.Stream) int {
	if a == nil || a.SampleRate <= 0 || a.SampleRate > 96000 {
		return 48000
	}
	return a.SampleRate
}

// softwareThreads bounds a software encode, so one viewer can't take every
// core from the others.
func softwareThreads(height int) int {
	n := 8
	switch {
	case height <= 576:
		n = 2
	case height <= 1080:
		n = 4
	}
	return min(n, runtime.NumCPU())
}

// pipeline is the hardware description a route uses.
func (hw HW) pipeline(route int) HW {
	switch route {
	case routeEncode:
		hw.Decode = false
	case routeSoftware:
		return HW{Kind: "software", H264Encoder: "libx264", HEVCEncoder: "libx265", Tonemap: hw.Tonemap, Dovi: hw.Dovi}
	}
	return hw
}

// upload hands software frames to the encoders that need them on the GPU.
func (hw HW) upload() string {
	if hw.Kind == "qsv" || hw.Kind == "vaapi" {
		return ",format=nv12,hwupload=extra_hw_frames=16"
	}
	return ""
}

// filter is the video filter chain for a source on this pipeline.
func (hw HW) filter(v *media.Stream, maxWidth int) string {
	hdr := v.HDR != ""
	switch {
	case v.DVProfile == 5 && hw.Dovi:
		return hw.DoviFilter(v.Width, v.Height, maxWidth)
	case hdr && hw.Dovi:
		return hw.HDRFilter(v.Width, v.Height, maxWidth)
	case !hw.Decode && hw.Kind != "software":
		soft := HW{Kind: "software", Tonemap: hw.Tonemap}
		return soft.VideoFilter(v.Width, v.Height, v.BitDepth, maxWidth, hdr) + hw.upload()
	}
	return hw.VideoFilter(v.Width, v.Height, v.BitDepth, maxWidth, hdr)
}

// fitFilter scales a source of another shape into a w×h picture with black
// bars, for a swapped source: the player was set up for that size.
func (hw HW) fitFilter(v *media.Stream, w, h int) string {
	fw, fh := w, v.Height*w/max(v.Width, 1)
	if fh > h {
		fw, fh = v.Width*h/max(v.Height, 1), h
	}
	f := []string{"scale=" + itoa(fw&^1) + ":" + itoa(fh&^1)}
	switch {
	case (v.DVProfile == 5 || v.HDR != "") && hw.Dovi:
		f = append(f, "tonemapx=tonemap=bt2390:t=bt709:m=bt709:p=bt709:r=tv:format=yuv420p")
	case v.HDR != "" && hw.Tonemap == "zscale":
		f = append(f, "zscale=t=linear:npl=100", "format=gbrpf32le", "zscale=p=bt709", "tonemap=tonemap=hable:desat=0",
			"zscale=t=bt709:m=bt709:r=tv")
	}
	f = append(f, "pad="+itoa(w)+":"+itoa(h)+":(ow-iw)/2:(oh-ih)/2", "setsar=1", "format=yuv420p")
	return strings.Join(f, ",") + hw.upload()
}

// args builds the ffmpeg command for a run starting at segment n, and says
// which route it takes. Called with t.mu held.
func (t *transcoder) args(n, gen int) ([]string, int) {
	s := t.s
	full := s.m.HW()
	s.srcMu.RLock()
	info, audio, swapped := s.Info, s.encAudio, s.swapped
	s.srcMu.RUnlock()
	v := info.PrimaryVideo()

	// Dolby Vision profile 5 is only watchable with its metadata applied, and
	// GPU decoders drop it.
	dovi := v != nil && v.DVProfile == 5 && full.Dovi
	fit := false
	if v != nil && swapped {
		w, h := outputSize(v.Width, v.Height, s.MaxWidth)
		fit = w != s.outW || h != s.outH
	}
	route := t.route(full, dovi || fit)
	hw := full.pipeline(route)

	args := []string{"-nostdin", "-hide_banner", "-v", "error", "-y", "-nostats", "-progress", "pipe:1"}
	if route == routeEncode {
		args = append(args, full.DeviceArgs()...)
	} else {
		args = append(args, hw.DecodeArgs()...)
	}
	// The encode keeps a minute or so ahead of the player and no more than
	// twice its pace: run flat out, one read a whole streamed file (5 GB in
	// a minute and a half) and took the encoder from everyone else's.
	args = append(args, "-readrate", "2", "-readrate_initial_burst", "60")
	startTS := s.plan[n].start
	// Times count from the start of the file, whatever the file calls it, so
	// every run and every source share the playlist's timeline.
	args = append(args, "-copyts", "-start_at_zero", "-ss", fmtTS(startTS))
	args = append(args, s.inputArgs()...)
	if v != nil {
		args = append(args, "-map", fmt.Sprintf("0:v:%d", v.TypeIdx))
	}
	if audio >= 0 {
		args = append(args, "-map", fmt.Sprintf("0:a:%d", audio))
	}
	if v != nil {
		var vf string
		if fit {
			vf = hw.fitFilter(v, s.outW, s.outH)
		} else {
			vf = hw.filter(v, s.MaxWidth)
		}
		if swapped && s.gop > 0 {
			// The same frame rate as before, so segments stay on the grid.
			if o := s.orig.PrimaryVideo(); o != nil && o.FrameRate > 0 {
				num, den := frameDur(o.FrameRate)
				vf = fmt.Sprintf("fps=%d/%d,%s", den, num, vf)
			}
		}
		args = append(args, "-vf", vf)
		args = append(args, hw.EncodeArgs(s.KbpsTarget)...)
		// No B-frames: every encoder then stamps frames alike, so segments from
		// another run, encoder or source play after the same init file. Each
		// keyframe carries its own parameter sets for the same reason.
		args = append(args, "-bf", "0", "-bsf:v", "dump_extra=freq=keyframe")
		if route == routeSoftware {
			args = append(args, "-threads", strconv.Itoa(softwareThreads(s.outH)))
		}
		// Keyframes exactly on segment boundaries so the playlist is deterministic.
		if s.gop > 0 {
			g := strconv.Itoa(s.gop)
			args = append(args, "-g", g, "-keyint_min", g, "-sc_threshold", "0")
			if hw.Kind == "qsv" {
				args = append(args, "-idr_interval", "0")
			}
		} else {
			args = append(args, "-force_key_frames", fmt.Sprintf("expr:gte(t,%s+n_forced*%s)", fmtTS(startTS), fmtTS(s.segLen)),
				"-sc_threshold", "0")
		}
	}
	if audio >= 0 {
		if s.Decision.AudioCopy {
			// TrueHD in MP4 is still marked experimental.
			args = append(args, "-c:a", "copy", "-strict", "experimental")
		} else {
			args = append(args, "-c:a", "aac", "-b:a", "256k", "-ac", "2", "-ar", strconv.Itoa(s.audioRate))
		}
	}
	args = append(args, "-sn", "-dn", "-map_chapters", "-1", "-map_metadata", "-1",
		"-output_ts_offset", fmtTS(tsOffset),
		"-f", "hls", "-hls_time", fmtTS(s.segLen), "-hls_list_size", "0", "-hls_segment_type", "fmp4",
		// Decode times in each segment are the file's, not the run's.
		"-hls_segment_options", "movflags=+frag_discont",
		"-hls_flags", "temp_file+independent_segments", "-start_number", strconv.Itoa(n),
		"-hls_fmp4_init_filename", fmt.Sprintf("init_%d.mp4", gen),
		"-hls_segment_filename", filepath.Join(t.dir(), "%d.m4s"),
		filepath.Join(t.dir(), "ffmpeg.m3u8"))
	return args, route
}
