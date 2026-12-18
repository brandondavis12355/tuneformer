package main

import (
	"strings"
	"testing"
	"time"
)

func TestShowMenuOnlyWithoutActionFlags(t *testing.T) {
	u := &UI{tty: false}
	if showMenu(u, options{}) {
		t.Fatal("menu shown without a terminal")
	}
	for _, o := range []options{{out: "x"}, {yes: true}, {dryRun: true}, {resources: "mobile_app"}, {noMenu: true}} {
		if showMenu(&UI{tty: true}, o) {
			t.Fatalf("menu shown with %+v", o)
		}
	}
}

func TestWrapKeepsWidth(t *testing.T) {
	for _, l := range wrap(strings.Repeat("word ", 40), 30) {
		if len(l) > 30 {
			t.Fatalf("line too long: %q", l)
		}
	}
	if got := wrap("", 10); len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}

func TestSetupGuideFitsTheTerminal(t *testing.T) {
	for _, p := range setupPermissions {
		if len(p.name) > guideWidth {
			t.Fatalf("%s is too long", p.name)
		}
	}
	if len(setupSteps) != 6 {
		t.Fatalf("the guide and README.md list six steps, got %d", len(setupSteps))
	}
}

func TestNum(t *testing.T) {
	for n, want := range map[int]string{0: "0", 999: "999", 1000: "1,000", 25433: "25,433", 1234567: "1,234,567", -4500: "-4,500"} {
		if got := num(n); got != want {
			t.Errorf("num(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestShadowLine(t *testing.T) {
	if got := shadowLine("", 7*time.Second); got != "    ↳ still working · 7s" {
		t.Fatalf("got %q", got)
	}
	long := shadowLine(strings.Repeat("x", 500), 12*time.Second)
	if n := len([]rune(long)); n > 100 || !strings.HasSuffix(long, "…") {
		t.Fatalf("not cut to the terminal: %d runes", n)
	}
}

func TestSpinnerRestartsTheClockForANewAction(t *testing.T) {
	s := &Spinner{text: "a", since: time.Now().Add(-time.Minute), detail: "old"}
	s.Update("a", 1, 2)
	if s.detail != "old" || time.Since(s.since) < time.Minute {
		t.Fatal("same action lost its clock")
	}
	s.Update("b", 0, 0)
	if s.detail != "" || time.Since(s.since) > time.Second {
		t.Fatal("new action kept the old clock or detail")
	}
}

func TestEveryCatalogTypeHasAKnownPermission(t *testing.T) {
	known := map[string]bool{}
	for _, p := range setupPermissions {
		known[p.name] = true
	}
	for _, rt := range Catalog {
		if p := permissionFor(rt); !known[p] {
			t.Errorf("%s: permission %q is not in the setup guide", rt.TfType, p)
		}
	}
}
