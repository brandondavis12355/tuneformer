package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var testNow = time.Date(2026, 12, 17, 15, 4, 5, 0, time.UTC)

func TestResolveTarget(t *testing.T) {
	base := t.TempDir()

	empty := filepath.Join(base, "empty")
	write(t, filepath.Join(empty, ".keep-dir-only"), "")
	missing := filepath.Join(base, "new-folder")

	busy := filepath.Join(base, "Documents")
	write(t, filepath.Join(busy, "notes.txt"), "mine")
	write(t, filepath.Join(busy, "main.tf"), "terraform {}\n")

	earlier := filepath.Join(base, "earlier")
	write(t, filepath.Join(earlier, "provider.tf"), "# Written by tuneformer.\n")
	write(t, filepath.Join(earlier, reportFile), "# report\n")

	cases := []struct {
		name, picked, want string
		replacing          bool
	}{
		{"folder that does not exist yet", missing, missing, false},
		{"folder with other files gets a subfolder", busy, filepath.Join(busy, "intune-export-20261217-150405"), false},
		{"earlier export is replaced", earlier, earlier, true},
		{"folder with a stray file gets a subfolder", empty, filepath.Join(empty, "intune-export-20261217-150405"), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, replacing, err := resolveTarget(c.picked, testNow)
			if err != nil || got != c.want || replacing != c.replacing {
				t.Fatalf("got %q (replacing %v, err %v), want %q (replacing %v)", got, replacing, err, c.want, c.replacing)
			}
		})
	}

	trulyEmpty := t.TempDir()
	if got, _, _ := resolveTarget(trulyEmpty, testNow); got != trulyEmpty {
		t.Fatalf("an empty folder should be used as is, got %q", got)
	}
}

// A report alone does not make a folder an earlier export when it also holds someone else's configuration.
func TestResolveTargetEarlierExportWithForeignFiles(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, reportFile), "# report\n")
	write(t, filepath.Join(dir, "main.tf"), "terraform {}\n")
	got, replacing, err := resolveTarget(dir, testNow)
	if err != nil || replacing || !strings.HasPrefix(got, filepath.Join(dir, "intune-export-")) {
		t.Fatalf("got %q replacing %v err %v", got, replacing, err)
	}
}

func TestChooseOutDirNeedsOutWithoutATerminal(t *testing.T) {
	called := false
	pickFolder = func(bool) string { called = true; return t.TempDir() }
	t.Cleanup(func() { pickFolder = defaultPickFolder })
	_, _, err := chooseOutDir(&UI{tty: false}, options{}, testNow)
	if err == nil || !strings.Contains(err.Error(), "-out") || called {
		t.Fatalf("err %v, picker called %v", err, called)
	}
}

func TestChooseOutDirUsesOutWithoutAsking(t *testing.T) {
	pickFolder = func(bool) string { t.Fatal("asked although -out was given"); return "" }
	t.Cleanup(func() { pickFolder = defaultPickFolder })
	dir := filepath.Join(t.TempDir(), "x")
	got, replacing, err := chooseOutDir(&UI{tty: true}, options{out: dir}, testNow)
	if err != nil || got != dir || replacing {
		t.Fatalf("got %q replacing %v err %v", got, replacing, err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("the folder was created before the export was saved: %v", err)
	}
}

func TestExpandHome(t *testing.T) {
	t.Setenv("HOME", "/Users/someone")
	if got := expandHome("~/Exports"); got != "/Users/someone/Exports" {
		t.Fatalf("got %q", got)
	}
	if got := expandHome("/abs/~x"); got != "/abs/~x" {
		t.Fatalf("got %q", got)
	}
}
