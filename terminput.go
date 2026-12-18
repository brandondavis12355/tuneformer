package main

import (
	"bufio"
	"os"
	"strings"
	"sync"
)

// Keys pressed while tuneformer works must never answer a later question: a stray Enter during a long plan would
// otherwise accept "Save these files? [Y/n]". So while work runs the terminal neither shows nor line-edits keys
// (Ctrl-C still cancels), and every prompt throws away whatever was typed before it was asked.

// stdin is shared by every prompt, so no reader buffers input meant for another.
var stdin = bufio.NewReader(os.Stdin)

var held struct {
	sync.Mutex
	restore func()
}

// holdKeys stops the terminal from echoing and line-editing keys until releaseKeys. It does nothing when stdin is
// not a terminal or keys are already held.
func holdKeys() {
	held.Lock()
	defer held.Unlock()
	if held.restore != nil || !stdinIsTerminal() {
		return
	}
	held.restore = quietTerminal()
}

// releaseKeys gives the terminal its settings back; safe to call more than once and on every exit path.
func releaseKeys() {
	held.Lock()
	defer held.Unlock()
	if held.restore != nil {
		held.restore()
		held.restore = nil
	}
}

// discardTypeAhead drops keys typed before a question: the terminal's queue and what stdin already buffered.
func discardTypeAhead() {
	if !stdinIsTerminal() {
		return // piped answers (tests, scripts) are meant to be read
	}
	flushTerminalInput()
	_, _ = stdin.Discard(stdin.Buffered())
}

// readAnswer reads one line typed after the question was shown.
func readAnswer() (string, error) {
	releaseKeys()
	discardTypeAhead()
	return stdin.ReadString('\n')
}

func stdinIsTerminal() bool {
	fi, err := os.Stdin.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

// trimmedAnswer is readAnswer without surrounding spaces; an error (EOF) reads as an empty answer.
func trimmedAnswer() string {
	s, _ := readAnswer()
	return strings.TrimSpace(s)
}
