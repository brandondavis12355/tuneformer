package main

import (
	"math"
	"strings"
)

// The splash's 3D look: block art is extruded down and to the right in darker blues, and its face is lit from the
// top. Without colour the sides are drawn with ░ so the depth still reads.

const bannerDepth = 2

var (
	deepNavy  = rgb{0, 28, 66}     // the far side of an extrusion
	faceLight = rgb{205, 235, 255} // light falling on the top of a face
)

// layers returns, for every cell of art extruded by depth, 0 if empty, 1 for the face and 1+k for the k-th side layer.
func layers(art [][]rune, depth int) [][]int {
	w := 0
	for _, row := range art {
		w = max(w, len(row))
	}
	filled := func(r, c int) bool { return r >= 0 && r < len(art) && c >= 0 && c < len(art[r]) && art[r][c] != ' ' }
	out := make([][]int, len(art)+depth)
	for r := range out {
		out[r] = make([]int, w+depth)
		for c := range out[r] {
			if filled(r, c) {
				out[r][c] = 1
				continue
			}
			for k := 1; k <= depth; k++ {
				if filled(r-k, c-k) {
					out[r][c] = 1 + k
					break
				}
			}
		}
	}
	return out
}

// sideColor shades side layer k (1 = nearest the face) of an extrusion depth deep.
func sideColor(k, depth int) rgb {
	return lerp(navyBlue, deepNavy, float64(k-1)/float64(max(depth-1, 1)))
}

// render3D draws art with depth. face colours a face cell (r, c) holding ch. over, if set, may replace any cell that
// is not empty: it returns the text to draw instead, or "" to draw the cell normally.
func (u *UI) render3D(art []string, depth int, face func(r, c int, ch rune) string, over func(r, c int) string) []string {
	grid := make([][]rune, len(art))
	for i, l := range art {
		grid[i] = []rune(l)
	}
	out := make([]string, 0, len(art)+depth)
	for r, row := range layers(grid, depth) {
		var b strings.Builder
		for c, k := range row {
			if k == 0 {
				b.WriteByte(' ')
				continue
			}
			if over != nil {
				if s := over(r, c); s != "" {
					b.WriteString(s)
					continue
				}
			}
			switch {
			case k == 1:
				b.WriteString(face(r, c, grid[r][c]))
			case u.color:
				b.WriteString(u.fg(sideColor(k-1, depth), "█"))
			default:
				b.WriteRune('░')
			}
		}
		out = append(out, strings.TrimRight(b.String(), " "))
	}
	return out
}

// topLit brightens c towards faceLight on the upper rows of art rows tall.
func topLit(c rgb, r, rows int) rgb {
	return lerp(c, faceLight, 0.4*(1-float64(r)/float64(max(rows-1, 1))))
}

// bannerLines renders the TUNEFORMER banner in 3D, its face shimmering along the blue ramp at phase.
func (u *UI) bannerLines(phase float64, depth int, over func(r, c int) string) []string {
	w := len([]rune(banner[0]))
	paint := func(r, c int, ch rune) string {
		face := lerp(rampAt(c, w, phase), skyBlue, 0.35) // faces stay well above the navy sides
		return u.fg(topLit(face, r, len(banner)), string(ch))
	}
	return u.render3D(banner, depth, paint, over)
}

// scaleArt squeezes art horizontally to frac of its width around its centre, as if it were turned away.
func scaleArt(art []string, frac float64) []string {
	out := make([]string, len(art))
	for i, l := range art {
		src := []rune(l)
		width := len(src)
		w := max(1, int(math.Round(float64(width)*frac)))
		left := (width - w) / 2
		var b strings.Builder
		b.WriteString(strings.Repeat(" ", left))
		for c := 0; c < w; c++ {
			b.WriteRune(src[c*width/w])
		}
		b.WriteString(strings.Repeat(" ", width-left-w))
		out[i] = b.String()
	}
	return out
}

// mirrorArt is art seen from behind: flipped left to right, with the marks in mark removed.
func mirrorArt(art []string, mark rune) []string {
	out := make([]string, len(art))
	for i, l := range art {
		src := []rune(l)
		for a, b := 0, len(src)-1; a < b; a, b = a+1, b-1 {
			src[a], src[b] = src[b], src[a]
		}
		out[i] = strings.ReplaceAll(string(src), string(mark), " ")
	}
	return out
}
