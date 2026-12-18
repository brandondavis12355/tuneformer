package main

import (
	"os"
	"syscall"
)

const (
	getTermios = syscall.TCGETS
	setTermios = syscall.TCSETS
)

// flushTerminalInput discards keys the terminal has queued but nobody has read (tcflush TCIFLUSH).
func flushTerminalInput() {
	_, _, _ = syscall.Syscall(syscall.SYS_IOCTL, os.Stdin.Fd(), syscall.TCFLSH, 0) // 0 = TCIFLUSH
}
