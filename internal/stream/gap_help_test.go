package stream

import (
	"math"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func newRecorder() *httptest.ResponseRecorder { return httptest.NewRecorder() }

// packetAt finds the packet shown at t in ffprobe's pts,size,pos lines.
func packetAt(t *testing.T, out []byte, at float64) (pos, size int64) {
	t.Helper()
	for _, l := range strings.Fields(string(out)) {
		f := strings.Split(l, ",")
		if len(f) < 3 {
			continue
		}
		if pts, err := strconv.ParseFloat(f[0], 64); err == nil && math.Abs(pts-at) < 0.002 {
			size, _ = strconv.ParseInt(f[1], 10, 64)
			pos, _ = strconv.ParseInt(f[2], 10, 64)
			return pos, size
		}
	}
	t.Fatalf("no packet at %.3f", at)
	return 0, 0
}

// voidOf is a Matroska Void element n bytes long.
func voidOf(n int) []byte {
	b := make([]byte, n)
	b[0], b[1] = 0xEC, 0x01
	for i, v := 0, n-9; i < 7; i++ {
		b[8-i] = byte(v >> (8 * i))
	}
	return b
}
