package main

import (
	"encoding/json"
	"strings"
	"testing"
)

const testSchema = `{"provider_schemas":{"registry.terraform.io/terraprovider/microsoft365wp":{"resource_schemas":{
 "microsoft365wp_mobile_app":{"block":{"attributes":{
  "display_name":{"type":"string","required":true},
  "win32_lob":{"optional":true,"nested_type":{"nesting_mode":"single","attributes":{
    "file_name":{"type":"string","required":true},
    "source_file":{"type":"string","required":true},
    "source_sha256":{"type":"string","required":true}}}}}}},
 "microsoft365wp_intune_branding_profile":{"block":{"attributes":{
  "display_name":{"type":"string","required":true},
  "privacy_url":{"type":"string","required":true},
  "theme":{"type":["object",{"r":"number"}],"required":true},
  "show_logo":{"type":"bool","optional":true}}}}}}}}`

func TestFillRequiredNestedAndTopLevel(t *testing.T) {
	schemas, err := parseSchemas([]byte(testSchema))
	if err != nil {
		t.Fatal(err)
	}
	block := strings.Split(`resource "microsoft365wp_mobile_app" "x" {
  display_name = "App"
  win32_lob = {
    file_name = "IntunePackage.intunewin"
    script = <<-EOT
  source_file = "inside a heredoc"
EOT
  }
}`, "\n")
	var res PostResult
	got := strings.Join(fillRequired(block, "microsoft365wp_mobile_app.x", schemas["microsoft365wp_mobile_app"], &res), "\n")
	for _, want := range []string{
		`    source_file = "` + placeholderString + `"`,
		`    source_sha256 = "` + placeholderString + `"`,
		`    ignore_changes = [win32_lob.source_file, win32_lob.source_sha256]`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	if !strings.HasSuffix(got, "  }\n}") {
		t.Errorf("lifecycle not at the end of the block:\n%s", got)
	}
	if len(res.Placeholders) != 2 {
		t.Errorf("placeholders %v", res.Placeholders)
	}
}

func TestFillRequiredSkipsUnguessableTypesAndPresentArguments(t *testing.T) {
	schemas, _ := parseSchemas([]byte(testSchema))
	block := []string{`resource "microsoft365wp_intune_branding_profile" "d" {`, `  privacy_url = "https://example.com"`, `}`}
	var res PostResult
	got := strings.Join(fillRequired(block, "a", schemas["microsoft365wp_intune_branding_profile"], &res), "\n")
	if !strings.Contains(got, `  display_name = "`+placeholderString+`"`) || strings.Contains(got, "theme =") ||
		strings.Count(got, "privacy_url") != 1 || !strings.Contains(got, "ignore_changes = [display_name]") {
		t.Fatalf("got\n%s", got)
	}
}

func TestFillRequiredLeavesCompleteBlocksAlone(t *testing.T) {
	schemas, _ := parseSchemas([]byte(testSchema))
	block := []string{`resource "microsoft365wp_mobile_app" "x" {`, `  display_name = "App"`, `}`}
	var res PostResult
	if got := fillRequired(block, "a", schemas["microsoft365wp_mobile_app"], &res); len(got) != 3 {
		t.Fatalf("changed a complete block: %v", got)
	}
}

func TestUnsolvedDropsFilledRequiredProblems(t *testing.T) {
	diags := []Diagnostic{
		{Summary: "Missing Configuration for Required Attribute", Detail: "Must set a configuration value for the win32_lob.source_file attribute as the provider has marked it as required."},
		{Summary: "Missing Configuration for Required Attribute", Detail: "Must set a configuration value for the theme attribute as the provider has marked it as required."},
	}
	got := unsolved(diags, []string{"microsoft365wp_mobile_app.x win32_lob.source_file"})
	if len(got) != 1 || !strings.Contains(got[0].Detail, "theme") {
		t.Fatalf("got %v", got)
	}
}

func TestPlaceholderBuildsNestedObjects(t *testing.T) {
	var a attrSchema
	if err := json.Unmarshal([]byte(`{"required":true,"nested_type":{"nesting_mode":"single","attributes":{
		"file_name":{"type":"string","required":true},"content":{"type":"string","required":true},"note":{"type":"string","optional":true}}}}`), &a); err != nil {
		t.Fatal(err)
	}
	want := `{ content = "` + placeholderString + `", file_name = "` + placeholderString + `" }`
	if got := placeholder(a); got != want {
		t.Fatalf("got %s", got)
	}
}
