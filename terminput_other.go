//go:build !darwin && !linux

package main

func quietTerminal() func() { return func() {} }

func flushTerminalInput() {}
