package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const driftTf = `resource "microsoft365wp_device_enrollment_configuration" "esp" {
  display_name = "ESP"
  windows10_esp = {
    allow_log_collection = true
  }
  assignments = [
    {
      target = {
        group_id = "g"
      }
    },
  ]
  script = <<-EOT
    x = {
  EOT
}

resource "microsoft365wp_device_category" "cat" {
  display_name = "Cat"
}
`

func planChangeFrom(t *testing.T, address, before, after string) planChange {
	t.Helper()
	var rc planChange
	rc.Address = address
	rc.Change.Actions = []string{"update"}
	if err := json.Unmarshal([]byte(before), &rc.Change.Before); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(after), &rc.Change.After); err != nil {
		t.Fatal(err)
	}
	rc.Change.AfterUnknown = map[string]any{"last_modified": true}
	return rc
}

func TestReconcileDriftPutsBackLostEmptyStrings(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "x.tf")
	os.WriteFile(f, []byte(driftTf), 0o644)
	changes := []planChange{
		planChangeFrom(t, "microsoft365wp_device_enrollment_configuration.esp",
			`{"display_name":"ESP","description":"","windows10_esp":{"allow_log_collection":true,"custom_error_message":""},
			  "assignments":[{"target":{"group_id":"g","filter_id":""}}],"last_modified":"t"}`,
			`{"display_name":"ESP","description":null,"windows10_esp":{"allow_log_collection":true,"custom_error_message":"Setup could not be completed."},
			  "assignments":[{"target":{"group_id":"g","filter_id":null}}],"last_modified":null}`),
		planChangeFrom(t, "microsoft365wp_device_category.cat", `{"display_name":"Cat","notes":"a"}`, `{"display_name":"Cat","notes":"b"}`),
	}
	restored, drift, err := ReconcileDrift(dir, changes)
	if err != nil {
		t.Fatal(err)
	}
	if restored != 3 {
		t.Fatalf("restored %d, want 3", restored)
	}
	b, _ := os.ReadFile(f)
	got := string(b)
	for _, want := range []string{
		"resource \"microsoft365wp_device_enrollment_configuration\" \"esp\" {\n  description = \"\"\n",
		"windows10_esp = {\n    custom_error_message = \"\"\n",
		"target = {\n        filter_id = \"\"\n",
		"    x = {\n  EOT", // heredoc untouched
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
	if len(drift) != 2 || drift[0].Address != "microsoft365wp_device_category.cat" || drift[0].Paths[0] != "notes" ||
		drift[1].Paths[0] != "last_modified (known after apply)" {
		t.Fatalf("drift %+v", drift)
	}
}

func TestDiffValuesTreatsListLengthChangeAsOne(t *testing.T) {
	d := diffValues(nil, map[string]any{"l": []any{"a"}}, map[string]any{"l": []any{"a", "b"}}, nil)
	if len(d) != 1 || d[0].String() != "l" || lostEmptyString(d[0]) {
		t.Fatalf("%+v", d)
	}
}
