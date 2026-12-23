//go:build windows

package diskspace

import (
	"syscall"
	"unsafe"
)

func usage(path string) (free, total int64, ok bool) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, 0, false
	}
	var avail, all uint64
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("GetDiskFreeSpaceExW")
	r, _, _ := proc.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&avail)), uintptr(unsafe.Pointer(&all)), 0)
	if r == 0 {
		return 0, 0, false
	}
	return int64(avail), int64(all), true
}
