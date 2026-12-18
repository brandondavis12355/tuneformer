//go:build darwin || linux

package main

import (
	"os"
	"syscall"
	"unsafe"
)

func ioctl(req uintptr, arg unsafe.Pointer) error {
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, os.Stdin.Fd(), req, uintptr(arg)); errno != 0 {
		return errno
	}
	return nil
}

// quietTerminal turns off echo and line editing (signals such as Ctrl-C stay on) and returns how to undo it.
func quietTerminal() func() {
	var saved syscall.Termios
	if ioctl(getTermios, unsafe.Pointer(&saved)) != nil {
		return func() {}
	}
	quiet := saved
	quiet.Lflag &^= syscall.ECHO | syscall.ICANON
	if ioctl(setTermios, unsafe.Pointer(&quiet)) != nil {
		return func() {}
	}
	return func() {
		flushTerminalInput() // keys queued while held are dropped, not handed to the next reader
		_ = ioctl(setTermios, unsafe.Pointer(&saved))
	}
}
