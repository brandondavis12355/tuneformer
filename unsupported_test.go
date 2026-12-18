package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUnexpressibleFindsResourcesWithoutSubtypeBlock(t *testing.T) {
	dir := t.TempDir()
	gen := strings.Join([]string{
		`# __generated__ by Terraform`,
		``,
		`resource "microsoft365wp_mobile_app" "good" {`, // line 3
		`  display_name = "Good"`,
		`  win32_lob = {`,
		`  }`,
		`}`,
		``,
		`resource "microsoft365wp_mobile_app" "catalog" {`, // line 9
		`  display_name = "Catalog"`,
		`}`,
	}, "\n")
	if err := os.WriteFile(filepath.Join(dir, generatedFile), []byte(gen), 0o644); err != nil {
		t.Fatal(err)
	}
	app := ResourceType{TfType: "mobile_app"}
	objects := []Object{
		{Type: app, GraphID: "g", Label: "good", ODataType: "#microsoft.graph.win32LobApp"},
		{Type: app, GraphID: "c", Label: "catalog", ODataType: "#microsoft.graph.win32CatalogApp"},
	}
	combo := Diagnostic{Summary: exactlyOneOf, Detail: "Exactly one of `win32_lob`, `ios_vpp` must be set.", File: generatedFile, Line: 9}
	diags := []Diagnostic{
		combo, combo,
		{Summary: "Missing required argument", Detail: "x", File: generatedFile, Line: 4},
	}
	got := unexpressible(dir, diags, objects)
	if len(got) != 1 {
		t.Fatalf("want only the catalog app, got %v", got)
	}
	reason := got["microsoft365wp_mobile_app.catalog"]
	if !strings.Contains(reason, "win32CatalogApp") {
		t.Fatalf("reason should name the Graph type: %q", reason)
	}
}

func TestUnexpressibleIgnoresOtherFiles(t *testing.T) {
	d := Diagnostic{Summary: exactlyOneOf, Detail: "Exactly one of `a`, `b` must be set.", File: "mobile_app.tf", Line: 1}
	if got := unexpressible(t.TempDir(), []Diagnostic{d}, nil); len(got) != 0 {
		t.Fatalf("only generated.tf diagnostics count, got %v", got)
	}
}

func TestUniqueDiagnostics(t *testing.T) {
	a := Diagnostic{Summary: "s", Detail: "d", File: "f.tf", Line: 3}
	b := Diagnostic{Summary: "s", Detail: "d", File: "f.tf", Line: 4}
	if got := uniqueDiagnostics([]Diagnostic{a, a, b, a}); len(got) != 2 {
		t.Fatalf("want 2, got %d", len(got))
	}
}

func TestSplitDropped(t *testing.T) {
	r := ExportResult{Dropped: []Dropped{{Reason: "read"}, {Reason: "sub", Unsupported: true}}}
	unreadable, unsupported := r.splitDropped()
	if len(unreadable) != 1 || len(unsupported) != 1 || unsupported[0].Reason != "sub" {
		t.Fatalf("got %v / %v", unreadable, unsupported)
	}
}
