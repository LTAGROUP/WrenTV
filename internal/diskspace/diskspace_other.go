//go:build !unix && !windows

package diskspace

func usage(string) (free, total int64, ok bool) { return 0, 0, false }
