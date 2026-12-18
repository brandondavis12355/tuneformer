package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSplitImportsWritesOneFilePerType(t *testing.T) {
	dir := t.TempDir()
	app := Object{Type: ResourceType{TfType: "mobile_app"}, GraphID: "a1", Name: "App", Label: "app"}
	asg := Object{Type: ResourceType{TfType: "terms_and_conditions_assignment"}, GraphID: "c1", ImportID: "p1/c1", Name: "Terms assignment", Label: "terms_assignment"}
	if err := WriteImports(dir, []Object{app, asg}); err != nil {
		t.Fatal(err)
	}
	names, err := SplitImports(dir, []Object{app, asg})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(names, []string{"mobile_app_import.tf", "terms_and_conditions_assignment_import.tf"}) {
		t.Fatalf("names %v", names)
	}
	if _, err := os.Stat(filepath.Join(dir, importFile)); !os.IsNotExist(err) {
		t.Fatal("imports.tf is still there")
	}
	b, _ := os.ReadFile(filepath.Join(dir, "terms_and_conditions_assignment_import.tf"))
	if !strings.Contains(string(b), `id = "p1/c1"`) || !writtenByTuneformer(filepath.Join(dir, "mobile_app_import.tf")) {
		t.Fatalf("unexpected import file:\n%s", b)
	}
}

func TestDependencyLines(t *testing.T) {
	got := dependencyLines(map[string]map[string]bool{"managed_device_mobile_app_configuration": {"mobile_app": true}})
	if len(got) != 1 || got[0] != "`managed_device_mobile_app_configuration` refers to `mobile_app`" {
		t.Fatalf("got %v", got)
	}
}
