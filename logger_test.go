package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestLogPathOnlyDropsQuery(t *testing.T) {
	if got := logPathOnly("/deviceAppManagement/mobileApps?$filter=displayName eq 'x'"); got != "/deviceAppManagement/mobileApps?…" {
		t.Fatalf("got %q", got)
	}
	if got := logPathOnly("/deviceManagement/roleScopeTags"); got != "/deviceManagement/roleScopeTags" {
		t.Fatalf("got %q", got)
	}
}

func TestPruneLogsKeepsTheNewest(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < keepLogs+5; i++ {
		name := filepath.Join(dir, fmt.Sprintf("tuneformer-20261217-%06d.log", i))
		if err := os.WriteFile(name, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	pruneLogs(dir)
	left, _ := filepath.Glob(filepath.Join(dir, "tuneformer-*.log"))
	if len(left) != keepLogs || filepath.Base(left[0]) != "tuneformer-20261217-000005.log" {
		t.Fatalf("kept %d, oldest %s", len(left), filepath.Base(left[0]))
	}
}
