package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Some Graph objects have a subtype the provider has no block for (Enterprise App Catalog Win32 apps, trusted root
// and PKCS certificate profiles, kiosk and domain join profiles, ...), or one it can only read (VPP apps). Terraform
// then generates a resource with none of the subtype blocks the provider requires exactly one of, which can never
// validate: no value a person could fill in makes it right. Those objects are left out, like unreadable ones.

// exactlyOneOf is the provider's validator error for a resource (or assignment settings) without its subtype block.
const exactlyOneOf = "Invalid Attribute Combination"

// unexpressible returns the address of every resource in generated.tf that a plan diagnostic shows has no subtype
// block, with the reason to report.
func unexpressible(dir string, diags []Diagnostic, objects []Object) map[string]string {
	var hits []Diagnostic
	for _, d := range diags {
		if d.Summary == exactlyOneOf && filepath.Base(d.File) == generatedFile && strings.Contains(d.Detail, "Exactly one of") {
			hits = append(hits, d)
		}
	}
	if len(hits) == 0 {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(dir, generatedFile))
	if err != nil {
		return nil
	}
	starts := resourceStarts(string(data))
	types := map[string]string{}
	for _, o := range objects {
		types[o.Address()] = o.ODataType
	}
	out := map[string]string{}
	for _, d := range hits {
		addr := d.Address
		if addr == "" {
			addr = resourceAt(starts, d.Line)
		}
		if addr == "" {
			continue
		}
		if _, seen := out[addr]; !seen {
			out[addr] = unsupportedReason(types[addr])
		}
	}
	return out
}

func unsupportedReason(odataType string) string {
	kind := strings.TrimPrefix(odataType, "#microsoft.graph.")
	if kind == "" {
		kind = "this object's subtype"
	}
	return fmt.Sprintf("the provider can't write %s as configuration: it has no settings block for it (or for its assignment settings), or only reads it", kind)
}

var resourceHeader = regexp.MustCompile(`^resource "(\w+)" "(\w+)" \{`)

// resourceStart is the first line (1-based) of a resource block and its address.
type resourceStart struct {
	line    int
	address string
}

func resourceStarts(hcl string) []resourceStart {
	var out []resourceStart
	for i, l := range strings.Split(hcl, "\n") {
		if m := resourceHeader.FindStringSubmatch(l); m != nil {
			out = append(out, resourceStart{line: i + 1, address: m[1] + "." + m[2]})
		}
	}
	return out
}

// resourceAt is the address of the block a line falls in (blocks follow each other, so the last start before it).
func resourceAt(starts []resourceStart, line int) string {
	addr := ""
	for _, s := range starts {
		if s.line > line {
			break
		}
		addr = s.address
	}
	return addr
}
