package main

import (
	"fmt"
	"math"
	"os"
	"os/signal"
	"strings"
	"time"
)

// The startup animation: a 3D managed laptop and phone are drawn by a neon scan line, the check on the screen pulses,
// the laptop turns round once and dissolves, and the TUNEFORMER banner assembles behind a neon edge, pops out of the
// screen and shimmers. See depth.go for the 3D rendering. It runs only on a colour
// terminal wide enough for the banner; Ctrl-C skips it.

// deviceArt: '#' is device outline (blue), 'g' is the managed check (green).
var deviceArt = []string{
	"  ######################            ",
	"  #                    #    ######  ",
	"  #                 gg #    #    #  ",
	"  #               gg   #    #    #  ",
	"  #     gg      gg     #    #    #  ",
	"  #       gg  gg       #    #    #  ",
	"  #         gg         #    #    #  ",
	"  #                    #    #    #  ",
	"  ######################    # ## #  ",
	"##########################  ######  ",
}

const introPopDepth = 3 // the deepest the banner gets while it pops out

const introPad = "                          " // centres the icon under the banner

// introFrame holds the cursor-moving state of one animation: every frame overwrites the last.
type introFrame struct {
	u     *UI
	lines int // lines drawn by the previous frame
	stop  chan os.Signal
}

// draw replaces the previous frame with lines.
func (f *introFrame) draw(lines []string) {
	var b strings.Builder
	if f.lines > 0 {
		fmt.Fprintf(&b, "\033[%dA", f.lines)
	}
	for len(lines) < f.lines { // a shorter frame must still overwrite the previous one's last lines
		lines = append(lines, "")
	}
	for _, l := range lines {
		b.WriteString("\033[2K")
		b.WriteString(l)
		b.WriteString("\033[0m\n")
	}
	fmt.Print(b.String())
	f.lines = len(lines)
}

// wait pauses between frames and reports false once Ctrl-C was pressed.
func (f *introFrame) wait(d time.Duration) bool {
	select {
	case <-f.stop:
		return false
	case <-time.After(d):
		return true
	}
}

// clear erases the previous frame and leaves the cursor where it started.
func (f *introFrame) clear() {
	if f.lines > 0 {
		fmt.Printf("\033[%dA\033[J", f.lines)
	}
	f.lines = 0
}

// canAnimate reports whether the intro fits: colour, a terminal, and room for the banner.
func (u *UI) canAnimate() bool {
	if !u.color || !u.tty || os.Getenv("TUNEFORMER_NO_INTRO") != "" {
		return false
	}
	w := terminalWidth()
	return w == 0 || w >= visibleLen(banner[0])+introPopDepth+4 // 0: width unknown, assume a normal terminal
}

// Intro plays the startup animation; it returns early if Ctrl-C is pressed.
func (u *UI) Intro() {
	f := &introFrame{u: u, stop: make(chan os.Signal, 1)}
	signal.Notify(f.stop, os.Interrupt)
	defer signal.Stop(f.stop)
	fmt.Print("\033[?25l")
	defer fmt.Print("\033[?25h")
	ok := f.device() && f.assemble()
	f.clear()
	if !ok {
		fmt.Print("\033[?25h")
		releaseKeys()
		os.Exit(130)
	}
}

// device draws the laptop in 3D behind a scan line, pulses the check, turns the laptop round, then dissolves it.
func (f *introFrame) device() bool {
	u := f.u
	const depth = 2
	rows := len(deviceArt)
	face := func(pulse float64, body rgb) func(r, c int, ch rune) string {
		return func(r, c int, ch rune) string {
			if ch == 'g' {
				return u.fg(lerp(okGreen, rgb{220, 255, 200}, pulse), "█")
			}
			return u.fg(topLit(body, r, rows), "█")
		}
	}
	pad := func(lines []string) []string {
		for i := range lines {
			lines[i] = introPad + lines[i]
		}
		return lines
	}
	height := rows + depth
	width := len(deviceArt[0]) + depth

	for upTo := 0; upTo <= height; upTo++ { // a neon scan line sweeps down and leaves the laptop behind it
		lines := u.render3D(deviceArt, depth, face(0, intuneBlue), func(r, c int) string {
			if r >= upTo {
				return " "
			}
			return ""
		})
		if upTo < height {
			lines[upTo] = u.fg(okGreen, strings.Repeat("▀", width))
		}
		f.draw(pad(lines))
		if !f.wait(30 * time.Millisecond) {
			return false
		}
	}
	for _, p := range []float64{0.5, 1, 0.5, 0} { // the check pulses: managed
		f.draw(pad(u.render3D(deviceArt, depth, face(p, intuneBlue), nil)))
		if !f.wait(70 * time.Millisecond) {
			return false
		}
	}
	back := mirrorArt(deviceArt, 'g')
	const turns = 18
	for i := 1; i <= turns; i++ { // one full turn: the edge, then the back, then the front again
		cos := math.Cos(2 * math.Pi * float64(i) / turns)
		art, body := deviceArt, intuneBlue
		if cos < 0 {
			art, body = back, rgb{0, 95, 180}
		}
		f.draw(pad(u.render3D(scaleArt(art, math.Abs(cos)), depth, face(0, body), nil)))
		if !f.wait(38 * time.Millisecond) {
			return false
		}
	}
	if !f.wait(200 * time.Millisecond) {
		return false
	}
	for step := 1; step <= 8; step++ { // dissolve in a scattered order
		f.draw(pad(u.render3D(deviceArt, depth, face(0, intuneBlue), func(r, c int) string {
			switch g := step - scatter(r, c)%6; {
			case g >= 3:
				return " "
			case g == 2:
				return u.fg(navyBlue, "·")
			case g == 1:
				return u.fg(navyBlue, "░")
			}
			return ""
		})))
		if !f.wait(45 * time.Millisecond) {
			return false
		}
	}
	return true
}

// assemble reveals the flat banner behind a neon edge, pops it out of the screen, then shimmers it.
func (f *introFrame) assemble() bool {
	u := f.u
	width := len([]rune(banner[0]))
	f.clear()
	for edge := 0; edge <= width+3; edge += 3 {
		f.draw(u.bannerLines(0, 0, func(r, c int) string {
			switch {
			case c >= edge:
				return " "
			case c >= edge-3:
				return u.fg(okGreen, "█")
			}
			return ""
		}))
		if !f.wait(14 * time.Millisecond) {
			return false
		}
	}
	for _, d := range []int{1, 2, introPopDepth, bannerDepth} { // pops out, overshoots, settles
		f.draw(u.bannerLines(0, d, nil))
		if !f.wait(55 * time.Millisecond) {
			return false
		}
	}
	for s := 0; s < 16; s++ {
		f.draw(u.bannerLines(float64(s)/16, bannerDepth, nil))
		if !f.wait(35 * time.Millisecond) {
			return false
		}
	}
	return true
}

// scatter is a small integer hash so cells dissolve in an order that looks random but is the same every run.
func scatter(r, c int) int {
	h := uint32(r*73856093) ^ uint32(c*19349663)
	h ^= h >> 13
	h *= 0x5bd1e995
	h ^= h >> 15
	return int(h & 0xffff)
}
