package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func stage(t *testing.T, files ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("# Written by tuneformer\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, ".terraform"), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestStagedFilesLeavesTerraformFolderBehind(t *testing.T) {
	got, err := stagedFiles(stage(t, "provider.tf", "imports.tf"))
	if err != nil || !slices.Equal(got, []string{"imports.tf", "provider.tf"}) {
		t.Fatalf("got %v err %v", got, err)
	}
}

func TestSaveStagedMovesIntoNewFolder(t *testing.T) {
	staging := stage(t, "provider.tf", reportFile)
	target := filepath.Join(t.TempDir(), "out")
	if err := saveStaged(staging, target, false); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"provider.tf", reportFile} {
		if _, err := os.Stat(filepath.Join(target, f)); err != nil {
			t.Fatalf("%s not saved: %v", f, err)
		}
	}
	if _, err := os.Stat(filepath.Join(target, ".terraform")); !os.IsNotExist(err) {
		t.Fatal(".terraform was saved")
	}
}

func TestSaveStagedRechecksTarget(t *testing.T) {
	target := t.TempDir()
	// the folder gained a file tuneformer didn't write while the export ran
	if err := os.WriteFile(filepath.Join(target, "main.tf"), []byte("resource {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := saveStaged(stage(t, "provider.tf"), target, true); err == nil {
		t.Fatal("saved over a foreign main.tf")
	}
	if b, _ := os.ReadFile(filepath.Join(target, "main.tf")); string(b) != "resource {}\n" {
		t.Fatal("main.tf was changed")
	}
}
