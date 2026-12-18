package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeTerraform is a shell script standing in for terraform: init succeeds, and plan writes generated.tf from the
// objects still in imports.tf, reporting the provider's "exactly one of" error for the catalog app while it is there.
const fakeTerraform = `#!/bin/sh
case "$1" in
init) exit 0 ;;
plan)
  if grep -q '\.catalog' imports.tf; then
    printf 'resource "microsoft365wp_mobile_app" "good" {\n  win32_lob = {\n  }\n}\n\nresource "microsoft365wp_mobile_app" "catalog" {\n  display_name = "Catalog"\n}\n' > generated.tf
    echo '{"type":"diagnostic","diagnostic":{"severity":"error","summary":"Invalid Attribute Combination","detail":"Exactly one of ` + "`win32_lob`" + ` must be set.","range":{"filename":"generated.tf","start":{"line":6}}}}'
    echo '{"type":"diagnostic","diagnostic":{"severity":"error","summary":"Invalid Attribute Combination","address":"microsoft365wp_mobile_app.catalog","detail":"Exactly one of ` + "`win32_lob`" + ` must be set."}}'
    echo '{"type":"diagnostic","diagnostic":{"severity":"error","summary":"Missing Configuration for Required Attribute","address":"microsoft365wp_mobile_app.good","detail":"Must set a configuration value for the win32_lob.source_file attribute"}}'
    exit 1
  fi
  printf 'resource "microsoft365wp_mobile_app" "good" {\n  win32_lob = {\n  }\n}\n' > generated.tf
  echo '{"type":"diagnostic","diagnostic":{"severity":"error","summary":"Missing Configuration for Required Attribute","address":"microsoft365wp_mobile_app.good","detail":"Must set a configuration value for the win32_lob.source_file attribute"}}'
  exit 1 ;;
esac
exit 2
`

func TestExportLeavesOutObjectsTheProviderCannotWrite(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "terraform")
	if err := os.WriteFile(bin, []byte(fakeTerraform), 0o755); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	app := ResourceType{TfType: "mobile_app"}
	objects := []Object{
		{Type: app, GraphID: "g", Label: "good", ODataType: "#microsoft.graph.win32LobApp"},
		{Type: app, GraphID: "c", Label: "catalog", ODataType: "#microsoft.graph.win32CatalogApp"},
	}
	tf := Terraform{Bin: bin, Dir: dir, Env: os.Environ()}
	res, err := Export(t.Context(), tf, ProviderSource{Address: "terraprovider/microsoft365wp"}, objects, func(string, int, int) {})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Objects) != 1 || res.Objects[0].Label != "good" {
		t.Fatalf("kept %v", res.Objects)
	}
	if len(res.Dropped) != 1 || !res.Dropped[0].Unsupported || !strings.Contains(res.Dropped[0].Reason, "win32CatalogApp") {
		t.Fatalf("dropped %+v", res.Dropped)
	}
	// the placeholder problem stays, as a generated config problem pointed at the block (post-processing fills it in)
	if len(res.ConfigErrs) != 1 || res.ConfigErrs[0].File != generatedFile || res.ConfigErrs[0].Line != 1 {
		t.Fatalf("config errors: %+v", res.ConfigErrs)
	}
	imports, _ := os.ReadFile(filepath.Join(dir, importFile))
	if strings.Contains(string(imports), "catalog") {
		t.Fatal("the left-out object still has an import block")
	}
}
