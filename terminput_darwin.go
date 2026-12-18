package main

import (
	"syscall"
	"unsafe"
)

const (
	getTermios = syscall.TIOCGETA
	setTermios = syscall.TIOCSETA
)

// flushTerminalInput discards keys the terminal has queued but nobody has read (tcflush TCIFLUSH).
func flushTerminalInput() {
	which := 1 // FREAD: the input queue
	_ = ioctl(syscall.TIOCFLUSH, unsafe.Pointer(&which))
}
