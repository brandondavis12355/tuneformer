package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const importFile = "imports.tf"

// ProviderSource is the registry address written into provider.tf.
type ProviderSource struct {
	Address string // e.g. terraprovider/microsoft365wp
	Version string // version constraint, empty for a local (dev override) build
}

// IsFork reports whether the source is an extended provider build (fork), which can have the extra Intune resources.
func (p ProviderSource) IsFork() bool {
	return !strings.EqualFold(p.Address, upstreamProvider)
}

// WriteProject writes provider.tf and one imports.tf holding an import block per object. The provider block has
// no credentials: terraform gets them from ARM_TENANT_ID / ARM_CLIENT_ID / ARM_CLIENT_SECRET in its environment.
func WriteProject(dir string, src ProviderSource, objects []Object) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	source := fmt.Sprintf("source = %q", src.Address)
	if src.Version != "" {
		source = fmt.Sprintf("source  = %q\n      version = %q", src.Address, src.Version)
	}
	provider := fmt.Sprintf(`# Written by tuneformer. Credentials come from the environment (ARM_TENANT_ID, ARM_CLIENT_ID,
# ARM_CLIENT_SECRET), never from this folder.
terraform {
  required_providers {
    microsoft365wp = {
      %s
    }
  }
}

provider "microsoft365wp" {}
`, source)
	if err := os.WriteFile(filepath.Join(dir, "provider.tf"), []byte(provider), 0o644); err != nil {
		return err
	}
	return WriteImports(dir, objects)
}

// WriteImports (re)writes imports.tf, sorted by type then label so reruns diff cleanly.
func WriteImports(dir string, objects []Object) error {
	sorted := append([]Object(nil), objects...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Address() < sorted[j].Address() })
	var b strings.Builder
	b.WriteString("# Written by tuneformer: one import block per Intune object.\n\n")
	for _, o := range sorted {
		fmt.Fprintf(&b, "# %s\nimport {\n  to = %s\n  id = %q\n}\n\n", oneLine(o.Name), o.Address(), o.importID())
	}
	return os.WriteFile(filepath.Join(dir, importFile), []byte(b.String()), 0o644)
}

// importSuffix names the per-type import files: mobile_app.tf gets mobile_app_import.tf.
const importSuffix = "_import.tf"

// SplitImports replaces imports.tf with one <type>_import.tf per resource type, next to that type's resource file,
// so an export can be adopted one type at a time by moving a pair of files. The pipeline works with the single
// imports.tf until the end, because error attribution reads its lines.
func SplitImports(dir string, objects []Object) ([]string, error) {
	byType := map[string][]Object{}
	for _, o := range objects {
		byType[o.Type.TfType] = append(byType[o.Type.TfType], o)
	}
	var names []string
	for t, objs := range byType {
		sort.SliceStable(objs, func(i, j int) bool { return objs[i].Address() < objs[j].Address() })
		var b strings.Builder
		fmt.Fprintf(&b, "# Written by tuneformer: import blocks for %s.tf. They only matter for the first apply; delete them\n# once the objects are in state.\n\n", t)
		for _, o := range objs {
			fmt.Fprintf(&b, "# %s\nimport {\n  to = %s\n  id = %q\n}\n\n", oneLine(o.Name), o.Address(), o.importID())
		}
		name := t + importSuffix
		if err := os.WriteFile(filepath.Join(dir, name), []byte(strings.TrimRight(b.String(), "\n")+"\n"), 0o644); err != nil {
			return names, err
		}
		names = append(names, name)
	}
	sort.Strings(names)
	if err := os.Remove(filepath.Join(dir, importFile)); err != nil && !os.IsNotExist(err) {
		return names, err
	}
	return names, nil
}

func oneLine(s string) string {
	s = strings.NewReplacer("\r", " ", "\n", " ").Replace(s)
	if s == "" {
		return "(no name)"
	}
	return s
}

// ImportLines maps the line of each "to = ..." in imports.tf to its address, so a diagnostic that only carries a
// file range can still be traced to its object.
func ImportLines(dir string) map[int]string {
	data, err := os.ReadFile(filepath.Join(dir, importFile))
	if err != nil {
		return nil
	}
	lines := strings.Split(string(data), "\n")
	out := map[int]string{}
	current := ""
	for i := len(lines) - 1; i >= 0; i-- { // walk up so every line of a block maps to that block's address
		l := strings.TrimSpace(lines[i])
		if strings.HasPrefix(l, "to = ") {
			current = strings.TrimPrefix(l, "to = ")
		}
		if l == "import {" {
			out[i+1] = current
			for j := i + 1; j < len(lines) && strings.TrimSpace(lines[j]) != "}"; j++ {
				out[j+1] = current
			}
		}
	}
	return out
}
