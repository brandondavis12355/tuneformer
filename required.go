package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Some objects can't satisfy the provider's schema as exported: Intune has no value for a required argument (the
// default Company Portal branding has no company name), or the value never leaves Intune (app packages: source_file
// and source_sha256). For those, fillRequired adds a typed placeholder and an ignore_changes entry, so validate
// passes and a plan of the import doesn't send the placeholder. The report lists every placeholder to fill in.

// attrSchema is one attribute of `terraform providers schema -json`.
type attrSchema struct {
	Type       json.RawMessage `json:"type"`
	Required   bool            `json:"required"`
	NestedType *struct {
		NestingMode string                `json:"nesting_mode"`
		Attributes  map[string]attrSchema `json:"attributes"`
	} `json:"nested_type"`
}

// resourceSchema is a resource type's schema; only its attributes are used.
type resourceSchema struct {
	Block struct {
		Attributes map[string]attrSchema `json:"attributes"`
	} `json:"block"`
}

// parseSchemas reads `terraform providers schema -json` output into resource type → schema.
func parseSchemas(data []byte) (map[string]resourceSchema, error) {
	var v struct {
		ProviderSchemas map[string]struct {
			ResourceSchemas map[string]resourceSchema `json:"resource_schemas"`
		} `json:"provider_schemas"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return nil, fmt.Errorf("reading the provider schema: %w", err)
	}
	out := map[string]resourceSchema{}
	for _, p := range v.ProviderSchemas {
		for name, s := range p.ResourceSchemas {
			out[name] = s
		}
	}
	return out, nil
}

// placeholderString marks a value tuneformer made up; search for it before managing anything with the export.
const placeholderString = "TUNEFORMER-FILL-IN"

// placeholder returns an HCL literal of the attribute's type, or "" when the type can't be guessed (maps, plain
// objects). A single nested attribute becomes an object of placeholders for its required attributes.
func placeholder(a attrSchema) string {
	if a.NestedType != nil {
		if a.NestedType.NestingMode != "single" {
			return ""
		}
		var parts []string
		for name, child := range a.NestedType.Attributes {
			if !child.Required {
				continue
			}
			v := placeholder(child)
			if v == "" {
				return ""
			}
			parts = append(parts, name+" = "+v)
		}
		sort.Strings(parts)
		return "{ " + strings.Join(parts, ", ") + " }"
	}
	var simple string
	if json.Unmarshal(a.Type, &simple) == nil {
		switch simple {
		case "string":
			return `"` + placeholderString + `"`
		case "number":
			return "0"
		case "bool":
			return "false"
		}
		return ""
	}
	var complex []json.RawMessage
	if json.Unmarshal(a.Type, &complex) == nil && len(complex) == 2 {
		var kind string
		_ = json.Unmarshal(complex[0], &kind)
		if kind == "list" || kind == "set" {
			return "[]"
		}
	}
	return ""
}

var (
	topAttr    = regexp.MustCompile(`^  (\w+)\s*=`)
	nestedOpen = regexp.MustCompile(`^  (\w+)\s*=\s*\{\s*$`)
	childAttr  = regexp.MustCompile(`^    (\w+)\s*=\s*(.*)$`)
)

// fillRequired adds placeholders for required top-level arguments, and required arguments of single nested
// attributes that are present, that the block lacks. block is one terraform-formatted resource block.
func fillRequired(block []string, address string, s resourceSchema, res *PostResult) []string {
	type span struct{ open, close int }
	present := map[string]bool{}
	nested := map[string]span{}
	children := map[string]map[string]string{} // nested attribute → child → value text
	current, heredoc := "", ""
	for i, line := range block {
		if heredoc != "" {
			if strings.TrimSpace(line) == heredoc {
				heredoc = ""
			}
			continue
		}
		if m := heredocStart.FindStringSubmatch(line); m != nil {
			heredoc = m[1]
		}
		if current != "" {
			if line == "  }" {
				nested[current] = span{nested[current].open, i}
				current = ""
			} else if m := childAttr.FindStringSubmatch(line); m != nil {
				children[current][m[1]] = m[2]
			}
			continue
		}
		if m := nestedOpen.FindStringSubmatch(line); m != nil && heredoc == "" {
			present[m[1]] = true
			if a, ok := s.Block.Attributes[m[1]]; ok && a.NestedType != nil && a.NestedType.NestingMode == "single" {
				current = m[1]
				nested[current] = span{open: i}
				children[current] = map[string]string{}
			}
			continue
		}
		if m := topAttr.FindStringSubmatch(line); m != nil {
			present[m[1]] = true
		}
	}

	var ignored []string
	inserts := map[int][]string{} // line index → lines to insert after it
	for name, sp := range nested {
		for child, a := range s.Block.Attributes[name].NestedType.Attributes {
			if !a.Required {
				continue
			}
			if _, ok := children[name][child]; ok {
				continue
			}
			value := placeholder(a)
			if value == "" {
				continue
			}
			inserts[sp.open] = append(inserts[sp.open], "    "+child+" = "+value)
			ignored = append(ignored, name+"."+child)
		}
	}
	end := len(block) - 1 // the resource's closing brace
	for name, a := range s.Block.Attributes {
		if a.Required && !present[name] {
			if value := placeholder(a); value != "" {
				inserts[end-1] = append(inserts[end-1], "  "+name+" = "+value)
				ignored = append(ignored, name)
			}
		}
	}
	if len(ignored) == 0 {
		return block
	}
	sort.Strings(ignored)
	for _, k := range inserts {
		sort.Strings(k)
	}
	for _, p := range ignored {
		res.Placeholders = append(res.Placeholders, address+" "+p)
	}
	out := make([]string, 0, len(block)+len(ignored)+5)
	for i, line := range block {
		if i == end {
			out = append(out, "  lifecycle {",
				"    # tuneformer: Intune returns no value for these required arguments (app packages and uploaded files",
				"    # never leave it), so they hold placeholders a plan must not send. Fill them in before removing this.",
				"    ignore_changes = ["+strings.Join(ignored, ", ")+"]",
				"  }")
		}
		out = append(out, line)
		out = append(out, inserts[i]...)
	}
	return out
}
