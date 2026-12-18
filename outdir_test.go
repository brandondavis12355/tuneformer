package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPrepareOutDirCreatesAFreshFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "new")
	if _, err := prepareOutDir(dir, false); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		t.Fatal("folder not created")
	}
}

func TestPrepareOutDirNeverTouchesARealProject(t *testing.T) {
	cases := map[string]func(dir string){
		"foreign .tf file":    func(d string) { write(t, filepath.Join(d, "main.tf"), "terraform {\n  backend \"s3\" {}\n}\n") },
		"local state":         func(d string) { write(t, filepath.Join(d, "terraform.tfstate"), "{}") },
		"workspace state":     func(d string) { write(t, filepath.Join(d, "terraform.tfstate.d", "prod", "terraform.tfstate"), "{}") },
		"backend initialised": func(d string) { write(t, filepath.Join(d, ".terraform", "terraform.tfstate"), "{}") },
		"foreign .tf.json":    func(d string) { write(t, filepath.Join(d, "main.tf.json"), "{}") },
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			setup(dir)
			write(t, filepath.Join(dir, "provider.tf"), "# Written by tuneformer.\n")
			if _, err := prepareOutDir(dir, true); err == nil {
				t.Fatal("accepted with -force")
			}
			if _, err := os.Stat(filepath.Join(dir, "provider.tf")); err != nil {
				t.Fatal("a file was removed from a refused folder")
			}
		})
	}
}

func TestPrepareOutDirReplacesAnEarlierExport(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "provider.tf"), "# Written by tuneformer. Credentials come from the environment\n")
	write(t, filepath.Join(dir, "mobile_app.tf"), "# Exported by tuneformer from Intune (read-only).\n")
	write(t, filepath.Join(dir, reportFile), "# report\n")
	if _, err := prepareOutDir(dir, false); err == nil || !strings.Contains(err.Error(), "-force") {
		t.Fatalf("a non-empty folder was accepted without -force: %v", err)
	}
	if _, err := prepareOutDir(dir, true); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"provider.tf", "mobile_app.tf"} {
		if _, err := os.Stat(filepath.Join(dir, f)); !os.IsNotExist(err) {
			t.Errorf("%s was not removed", f)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, reportFile)); err != nil {
		t.Error("a non-.tf file was removed")
	}
}

// Every .tf file tuneformer writes must start with a header that prepareOutDir recognises, or a rerun with -force
// would refuse tuneformer's own output.
func TestWrittenFilesCarryTheHeader(t *testing.T) {
	dir := t.TempDir()
	rt := ResourceType{TfType: "device_category"}
	if err := WriteProject(dir, ProviderSource{Address: "terraprovider/microsoft365wp"}, []Object{{Type: rt, GraphID: "x", Label: "x"}}); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, generatedFile), "resource \"microsoft365wp_device_category\" \"x\" {\n  display_name = \"X\"\n}\n")
	if _, err := PostProcess(dir, nil, PostOptions{}); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tf") && !writtenByTuneformer(filepath.Join(dir, e.Name())) {
			t.Errorf("%s lacks the tuneformer header", e.Name())
		}
	}
	if reason := notOurs(dir, entries); reason != "" {
		t.Errorf("tuneformer's own output was refused: %s", reason)
	}
}
