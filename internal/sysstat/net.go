package sysstat

import (
	"strconv"
	"strings"
)

// parseNetDev totals the bytes received and sent in Linux's /proc/net/dev.
func parseNetDev(text string) (down, up uint64) {
	for _, line := range strings.Split(text, "\n") {
		name, rest, ok := strings.Cut(line, ":")
		f := strings.Fields(rest)
		if !ok || len(f) < 9 || virtual(strings.TrimSpace(name)) {
			continue
		}
		rx, _ := strconv.ParseUint(f[0], 10, 64)
		tx, _ := strconv.ParseUint(f[8], 10, 64)
		down, up = down+rx, up+tx
	}
	return
}

// parseNetstat does the same for macOS's `netstat -ibn`, whose <Link#> rows
// hold each interface's totals. An interface without a hardware address has
// one column fewer, so the figures are counted from the end.
func parseNetstat(text string) (down, up uint64) {
	for _, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) < 10 || !strings.HasPrefix(f[2], "<Link#") || virtual(f[0]) {
			continue
		}
		rx, _ := strconv.ParseUint(f[len(f)-5], 10, 64)
		tx, _ := strconv.ParseUint(f[len(f)-2], 10, 64)
		down, up = down+rx, up+tx
	}
	return
}
