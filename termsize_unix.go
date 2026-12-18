//go:build darwin || linux

package main

import (
	"os"
	"syscall"
	"unsafe"
)

// terminalWidth returns stdout's width in columns, or 0 if it can't be read.
func terminalWidth() int {
	var ws struct{ row, col, x, y uint16 }
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, os.Stdout.Fd(), uintptr(syscall.TIOCGWINSZ), uintptr(unsafe.Pointer(&ws)))
	if errno != 0 {
		return 0
	}
	return int(ws.col)
}
