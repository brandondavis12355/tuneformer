package main

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

// Spinner animates one status line with an optional progress bar. Once the same action has run for shadowAfter,
// a dim line below it says what is being worked on and for how long. It is silent off a terminal.
type Spinner struct {
	ui      *UI
	mu      sync.Mutex
	text    string
	detail  string
	since   time.Time // when the current action (text) started
	current int
	total   int
	stop    chan struct{}
	done    chan struct{}
}

// shadowAfter is how long an action runs before the line below it explains what it is doing.
const shadowAfter = 5 * time.Second

// StartSpinner begins the animation; call Stop before printing anything else.
func (u *UI) StartSpinner(text string) *Spinner {
	s := &Spinner{ui: u, text: text, since: time.Now(), stop: make(chan struct{}), done: make(chan struct{})}
	if !u.tty {
		close(s.done)
		return s
	}
	go s.loop()
	return s
}

func (s *Spinner) loop() {
	defer close(s.done)
	frames := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	t := time.NewTicker(80 * time.Millisecond)
	defer t.Stop()
	shadow := false // whether the line below is in use
	for i := 0; ; i++ {
		select {
		case <-s.stop:
			if shadow {
				fmt.Print("\r\033[K\n\033[K\033[1A")
			}
			fmt.Print("\r\033[K")
			return
		case <-t.C:
			s.mu.Lock()
			text, detail, since, cur, total := s.text, s.detail, s.since, s.current, s.total
			s.mu.Unlock()
			bar := ""
			if total > 0 {
				bar = " " + s.ui.gradient(progressBar(cur, total, 24), float64(i)/40) + fmt.Sprintf(" %d/%d", cur, total)
			}
			line := fmt.Sprintf("\r  %s %s%s\033[K", s.ui.fg(intuneBlue, frames[i%len(frames)]), text, bar)
			if elapsed := time.Since(since); elapsed >= shadowAfter {
				line += "\n" + s.ui.fg(dimGray, shadowLine(detail, elapsed)) + "\033[K\033[1A"
				shadow = true
			} else if shadow {
				line += "\n\033[K\033[1A"
			}
			fmt.Print(line)
		}
	}
}

// shadowLine is the dim line below a long-running action, cut to the terminal width so it never wraps.
func shadowLine(detail string, elapsed time.Duration) string {
	if detail == "" {
		detail = "still working"
	}
	line := fmt.Sprintf("    ↳ %s · %s", detail, elapsed.Round(time.Second))
	width := terminalWidth()
	if width == 0 {
		width = 100
	}
	if r := []rune(line); len(r) > width-1 {
		line = string(r[:width-2]) + "…"
	}
	return line
}

// Detail sets what the line below a long-running action says.
func (s *Spinner) Detail(text string) {
	s.mu.Lock()
	s.detail = text
	s.mu.Unlock()
}

// Update changes the status text and progress (total 0 hides the bar).
func (s *Spinner) Update(text string, current, total int) {
	s.mu.Lock()
	if text != s.text { // a new action: its own clock and detail
		s.since, s.detail = time.Now(), ""
	}
	s.text, s.current, s.total = text, current, total
	s.mu.Unlock()
}

// Stop clears the spinner line.
func (s *Spinner) Stop() {
	select {
	case <-s.done:
		return
	default:
	}
	close(s.stop)
	<-s.done
}

func progressBar(current, total, width int) string {
	filled := min(current*width/max(total, 1), width)
	return strings.Repeat("█", filled) + strings.Repeat("░", width-filled)
}
