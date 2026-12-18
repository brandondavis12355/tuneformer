package main

import (
	"slices"
	"strings"
	"testing"
)

func TestLayersExtrudeDownRight(t *testing.T) {
	got := layers([][]rune{[]rune("#")}, 2)
	want := [][]int{{1, 0, 0}, {0, 2, 0}, {0, 0, 3}}
	for r := range want {
		if !slices.Equal(got[r], want[r]) {
			t.Fatalf("row %d: got %v, want %v", r, got[r], want[r])
		}
	}
}

func TestScaleArtKeepsWidthAndCentres(t *testing.T) {
	got := scaleArt([]string{"abcdef"}, 0.5)
	if got[0] != " ace  " {
		t.Fatalf("got %q", got[0])
	}
	if edge := scaleArt([]string{"abcdef"}, 0); len([]rune(edge[0])) != 6 {
		t.Fatalf("edge-on art changed width: %q", edge[0])
	}
}

func TestMirrorArtFlipsAndDropsMark(t *testing.T) {
	if got := mirrorArt([]string{"#g "}, 'g'); got[0] != "  #" {
		t.Fatalf("got %q", got[0])
	}
}

func TestBannerWithoutColourShadesSides(t *testing.T) {
	u := &UI{}
	lines := u.bannerLines(0, bannerDepth, nil)
	if len(lines) != len(banner)+bannerDepth {
		t.Fatalf("got %d lines", len(lines))
	}
	if lines[0] != strings.TrimRight(banner[0], " ") {
		t.Fatalf("face row changed: %q", lines[0])
	}
}
