package main

import (
	"fmt"
	"os"
	"strings"
)

// UI writes everything a person sees. Colours and animation are off when stdout is not a terminal or NO_COLOR is set.
type UI struct {
	color bool
	tty   bool
}

// NewUI detects whether stdout is an interactive terminal.
func NewUI() *UI {
	fi, err := os.Stdout.Stat()
	tty := err == nil && fi.Mode()&os.ModeCharDevice != 0
	return &UI{tty: tty, color: tty && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"}
}

type rgb struct{ r, g, b int }

// Intune palette: dark blue, Intune blue and light blue carry the look; green is the accent (success marks, the
// arrow, the underline). Amber and red keep their meaning for warnings and errors.
var (
	navyBlue   = rgb{0, 69, 140}    // #00458C
	intuneBlue = rgb{0, 120, 212}   // #0078D4
	skyBlue    = rgb{80, 180, 245}  // #50B4F5
	okGreen    = rgb{57, 255, 20}   // #39FF14 neon green
	warnAmber  = rgb{219, 155, 32}  // #DB9B20
	errRed     = rgb{215, 58, 73}   // #D73A49
	dimGray    = rgb{140, 150, 165} // blue-tinted gray
)

// blueRamp maps t in [0,1] onto dark blue → Intune blue → light blue.
func blueRamp(t float64) rgb {
	if t < 0.5 {
		return lerp(navyBlue, intuneBlue, t*2)
	}
	return lerp(intuneBlue, skyBlue, (t-0.5)*2)
}

func (u *UI) fg(c rgb, s string) string {
	if !u.color {
		return s
	}
	return fmt.Sprintf("\033[38;2;%d;%d;%dm%s\033[0m", c.r, c.g, c.b, s)
}

func (u *UI) bold(s string) string {
	if !u.color {
		return s
	}
	return "\033[1m" + s + "\033[0m"
}

func lerp(a, b rgb, t float64) rgb {
	return rgb{a.r + int(float64(b.r-a.r)*t), a.g + int(float64(b.g-a.g)*t), a.b + int(float64(b.b-a.b)*t)}
}

// gradient colours each rune of s along the dark blue → blue → light blue ramp, shifted by phase.
func (u *UI) gradient(s string, phase float64) string {
	if !u.color {
		return s
	}
	runes := []rune(s)
	var b strings.Builder
	for i, r := range runes {
		if r == ' ' {
			b.WriteRune(r)
			continue
		}
		c := rampAt(i, len(runes), phase)
		fmt.Fprintf(&b, "\033[38;2;%d;%d;%dm%c", c.r, c.g, c.b, r)
	}
	b.WriteString("\033[0m")
	return b.String()
}

// rampAt is the blue ramp colour of position i of n, shifted by phase; it ping-pongs so a shimmer has no seam.
func rampAt(i, n int, phase float64) rgb {
	t := float64(i)/float64(max(n-1, 1)) + phase
	t -= float64(int(t))
	if t > 0.5 {
		t = 1 - t
	}
	return blueRamp(t * 2)
}

var banner = []string{
	"████████ ██    ██ ███    ██ ███████ ███████  ██████  ██████  ███    ███ ███████ ██████ ",
	"   ██    ██    ██ ████   ██ ██      ██      ██    ██ ██   ██ ████  ████ ██      ██   ██",
	"   ██    ██    ██ ██ ██  ██ █████   █████   ██    ██ ██████  ██ ████ ██ █████   ██████ ",
	"   ██    ██    ██ ██  ██ ██ ██      ██      ██    ██ ██   ██ ██  ██  ██ ██      ██   ██",
	"   ██     ██████  ██   ████ ███████ ██       ██████  ██   ██ ██      ██ ███████ ██   ██",
}

// ClearScreen clears the visible terminal (scrollback is kept) before an export starts; it does nothing when stdout
// isn't a terminal or TERM is dumb, so piped output and logs stay clean.
func (u *UI) ClearScreen() {
	if u.tty && os.Getenv("TERM") != "dumb" {
		fmt.Print("\033[H\033[2J")
	}
}

// Splash shows the banner, after the startup animation when the terminal allows it (see intro.go).
func (u *UI) Splash(version string) {
	if u.canAnimate() {
		holdKeys() // keys pressed during the animation don't scribble over it; the menu discards them
		u.Intro()
	}
	u.Banner(version)
}

// Banner prints the 3D banner, its underline and the tagline, without the animation.
func (u *UI) Banner(version string) {
	tagline := u.fg(intuneBlue, "Intune") + "  " + u.fg(okGreen, "➜") + "  " + u.fg(skyBlue, "Terraform") +
		u.fg(dimGray, "   ·   read-only tenant snapshot   ·   "+version)
	for _, l := range u.bannerLines(0, bannerDepth, nil) {
		fmt.Println(l)
	}
	fmt.Println(u.fg(okGreen, "  "+strings.Repeat("▀", 12)) + u.fg(navyBlue, strings.Repeat("▀", visibleLen(banner[0])+bannerDepth-14)))
	fmt.Println("  " + tagline)
	fmt.Println()
}

// Step prints a finished pipeline step.
func (u *UI) Step(ok bool, msg string) {
	mark := u.fg(okGreen, "✔")
	if !ok {
		mark = u.fg(warnAmber, "▲")
	}
	fmt.Printf("  %s %s\n", mark, msg)
	if ok {
		logf("step: %s", msg)
	} else {
		logf("step (warning): %s", msg)
	}
}

// Fail prints a fatal error.
func (u *UI) Fail(err error) {
	logf("error: %v", err)
	fmt.Fprintf(os.Stderr, "\n  %s %v\n", u.fg(errRed, "✖"), err)
	if logPath != "" {
		fmt.Fprintf(os.Stderr, "    %s\n", u.fg(dimGray, "Details for troubleshooting: "+logPath))
	}
}

// Section prints a heading in the summary.
func (u *UI) Section(title string) { fmt.Printf("\n  %s\n", u.bold(u.gradient(title, 0))) }

// Row prints an aligned "label  value" line, with an optional dim note.
func (u *UI) Row(label string, value string, note string) {
	if note != "" {
		note = "  " + u.fg(dimGray, note)
	}
	fmt.Printf("    %-46s %s%s\n", label, value, note)
}

// Box draws a rounded panel around lines (used for the final summary).
func (u *UI) Box(lines []string) {
	width := 0
	for _, l := range lines {
		width = max(width, visibleLen(l))
	}
	edge := u.fg(intuneBlue, "╭"+strings.Repeat("─", width+2)+"╮")
	fmt.Println("  " + edge)
	for _, l := range lines {
		fmt.Printf("  %s %s%s %s\n", u.fg(intuneBlue, "│"), l, strings.Repeat(" ", width-visibleLen(l)), u.fg(intuneBlue, "│"))
	}
	fmt.Println("  " + u.fg(navyBlue, "╰"+strings.Repeat("─", width+2)+"╯"))
}

func visibleLen(s string) int {
	n, esc := 0, false
	for _, r := range s {
		switch {
		case r == '\033':
			esc = true
		case esc && r == 'm':
			esc = false
		case !esc:
			n++
		}
	}
	return n
}
