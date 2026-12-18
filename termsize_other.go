//go:build !darwin && !linux

package main

// terminalWidth is unknown on this platform; 0 means "assume it fits".
func terminalWidth() int { return 0 }
