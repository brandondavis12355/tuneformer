package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
)

// An export is built in a private staging folder and only moved into the output folder once the user says Save,
// so a cancelled or failed run leaves the output folder exactly as it was.

// errSaveCancelled is returned when the user declines to save the finished export.
var errSaveCancelled = errors.New("Cancelled, so nothing was saved")

// errInterrupted replaces the error of whatever was running when Ctrl-C was pressed.
var errInterrupted = errors.New("Stopped with Ctrl-C, so nothing was saved (Intune was not changed)")

// notSaved names what stays behind in staging: terraform's working folder, which holds the downloaded provider
// and is recreated by `terraform init` in the output folder.
var notSaved = map[string]bool{".terraform": true}

// newStaging creates the private (0700) staging folder.
func newStaging() (string, error) {
	return os.MkdirTemp("", "tuneformer-staging-")
}

// stagedFiles lists the files that saving would move, sorted.
func stagedFiles(staging string) ([]string, error) {
	entries, err := os.ReadDir(staging)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if !notSaved[e.Name()] && !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

// saveStaged moves the staged files into target. The target is checked again first (prepareOutDir), because the
// folder may have changed while the export ran.
func saveStaged(staging, target string, replacing bool) error {
	dir, err := prepareOutDir(target, replacing)
	if err != nil {
		return err
	}
	names, err := stagedFiles(staging)
	if err != nil {
		return err
	}
	for _, name := range names {
		if err := moveFile(filepath.Join(staging, name), filepath.Join(dir, name)); err != nil {
			return fmt.Errorf("saving %s: %w", name, err)
		}
	}
	return nil
}

// moveFile renames src to dst, copying when they are on different volumes.
func moveFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	fi, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, fi.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
