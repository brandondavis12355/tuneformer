package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSanitizeAndLabels(t *testing.T) {
	cases := map[string]string{
		"Win - BitLocker (Prod)": "win_bitlocker_prod",
		"2FA policy":             "x2fa_policy",
		"  ":                     "",
		"Café Wi‑Fi":             "caf_wi_fi",
	}
	for in, want := range cases {
		if got := Sanitize(in); got != want {
			t.Errorf("Sanitize(%q) = %q, want %q", in, got, want)
		}
	}
	l := NewLabeler()
	got := []string{l.Label("Dup", "a"), l.Label("Dup", "b"), l.Label("", "0f1e-22"), l.Label("dup_2", "c")}
	want := []string{"dup", "dup_2", "id_0f1e_22", "dup_2_2"}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("label %d = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestSelectTypesHidesForkOnly(t *testing.T) {
	for _, rt := range SelectTypes(false, nil) {
		if rt.ForkOnly {
			t.Fatalf("%s is fork-only but was selected for the upstream provider", rt.TfType)
		}
	}
	if len(SelectTypes(true, map[string]bool{"device_category": true})) != 1 {
		t.Fatal("filter did not select device_category for the fork")
	}
}

func TestImportLinesAndAttribution(t *testing.T) {
	dir := t.TempDir()
	rt := ResourceType{TfType: "device_category"}
	objs := []Object{{Type: rt, GraphID: "id-a", Name: "A", Label: "a"}, {Type: rt, GraphID: "id-b", Name: "B", Label: "b"}}
	if err := WriteImports(dir, objs); err != nil {
		t.Fatal(err)
	}
	lines := ImportLines(dir)
	data, _ := os.ReadFile(filepath.Join(dir, importFile))
	idLine := 0
	for i, l := range strings.Split(string(data), "\n") {
		if strings.Contains(l, `"id-b"`) {
			idLine = i + 1
		}
	}
	if lines[idLine] != "microsoft365wp_device_category.b" {
		t.Fatalf("line %d maps to %q", idLine, lines[idLine])
	}
	diags := []Diagnostic{
		{Summary: "Cannot import", File: importFile, Line: idLine},
		{Summary: "Unsupported type", Address: "microsoft365wp_device_category.a"},
		{Summary: "Invalid value", File: generatedFile, Line: 3, Address: "microsoft365wp_device_category.a"},
		{Summary: "Creation Of Terraform State Unsuccessful", Detail: "assertion failed (id is id-b)"},
	}
	failing, rest := attribute(diags, lines, idIndex(objs), nil)
	if len(failing) != 2 || len(rest) != 1 || !strings.Contains(failing["microsoft365wp_device_category.b"], "Cannot import") {
		t.Fatalf("failing=%v rest=%v", failing, rest)
	}
}

func TestPostProcess(t *testing.T) {
	dir := t.TempDir()
	gen := `# __generated__ by Terraform

resource "microsoft365wp_device_and_app_management_assignment_filter" "f" {
  display_name = "Filter"
  description  = null
}

resource "microsoft365wp_device_configuration" "wifi" {
  display_name = "Wi-Fi"
  pre_shared_key = "hunter2"
  password_required_type = "alphanumeric"
  wifi_password = null # sensitive
  assignments = [{
    target = { filter_id = "11111111-2222-3333-4444-555555555555", filter_type = "include" }
  }]
  script = <<-EOT
    "11111111-2222-3333-4444-555555555555" = null
  EOT
}
`
	if err := os.WriteFile(filepath.Join(dir, generatedFile), []byte(gen), 0o644); err != nil {
		t.Fatal(err)
	}
	objs := []Object{{Type: ResourceType{TfType: "device_and_app_management_assignment_filter"}, GraphID: "11111111-2222-3333-4444-555555555555", Label: "f"}}
	res, err := PostProcess(dir, objs, PostOptions{})
	if err != nil {
		t.Fatal(err)
	}
	cfg, _ := os.ReadFile(filepath.Join(dir, "device_configuration.tf"))
	s := string(cfg)
	for _, want := range []string{
		"filter_id = microsoft365wp_device_and_app_management_assignment_filter.f.id",
		`pre_shared_key = "REDACTED-BY-TUNEFORMER"`,
		`password_required_type = "alphanumeric"`,
		"wifi_password = null # sensitive",
		`    "11111111-2222-3333-4444-555555555555" = null`, // heredoc untouched
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in:\n%s", want, s)
		}
	}
	if strings.Contains(s, "hunter2") {
		t.Error("secret value survived")
	}
	if res.NullsGone != 1 || res.References != 1 || len(res.Redacted) != 1 || len(res.Sensitive) != 1 {
		t.Errorf("unexpected counts %+v", res)
	}
	if _, err := os.Stat(filepath.Join(dir, generatedFile)); !os.IsNotExist(err) {
		t.Error("generated.tf was not removed")
	}
}

func TestReadOnlyGuards(t *testing.T) {
	g := &GraphClient{}
	if err := g.do(t.Context(), "POST", graphBase+"/x", nil); err != ErrNotReadOnly {
		t.Fatalf("POST was not refused: %v", err)
	}
	if _, err := (Terraform{Bin: "terraform"}).run(t.Context(), "apply"); err == nil {
		t.Fatal("terraform apply was not refused")
	}
}
