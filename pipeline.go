package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const maxPlanRounds = 12

// Dropped is an object left out of the export because terraform could not import it, or (Unsupported) because the
// provider can't write its subtype as configuration.
type Dropped struct {
	Object      Object
	Reason      string
	Unsupported bool
}

// ExportResult is everything the summary and the report need.
type ExportResult struct {
	Objects    []Object // exported
	Dropped    []Dropped
	ConfigErrs []Diagnostic // problems terraform found in the generated config (kept, for a human to fix)
}

// Export writes the project, then plans with config generation, removing every object the provider fails to read
// and planning again, until the plan only has generated-config problems left (or none).
func Export(ctx context.Context, tf Terraform, src ProviderSource, objects []Object, status func(string, int, int)) (ExportResult, error) {
	res := ExportResult{Objects: objects}
	if err := WriteProject(tf.Dir, src, objects); err != nil {
		return res, err
	}
	status("Preparing Terraform (terraform init)", 0, 0)
	if err := tf.Init(ctx); err != nil {
		return res, err
	}
	for round := 1; round <= maxPlanRounds; round++ {
		status(fmt.Sprintf("Reading %s objects through Terraform (pass %d)", num(len(res.Objects)), round), 0, 0)
		diags, err := tf.Plan(ctx)
		if err != nil {
			return res, err
		}
		failing, rest := attribute(diags, ImportLines(tf.Dir), idIndex(res.Objects), generatedBlocks(tf.Dir))
		unsupported := map[string]bool{}
		if len(failing) == 0 {
			failing = unexpressible(tf.Dir, rest, res.Objects)
			for addr := range failing {
				unsupported[addr] = true
			}
		}
		if len(failing) == 0 {
			res.ConfigErrs = rest
			if unexplained := nonGenerated(rest); len(unexplained) > 0 {
				return res, fmt.Errorf("terraform plan failed: %s: %s", unexplained[0].Summary, firstLine(unexplained[0].Detail))
			}
			return res, nil
		}
		var keep []Object
		for _, o := range res.Objects {
			if reason, bad := failing[o.Address()]; bad {
				res.Dropped = append(res.Dropped, Dropped{Object: o, Reason: reason, Unsupported: unsupported[o.Address()]})
				continue
			}
			keep = append(keep, o)
		}
		res.Objects = keep
		if err := WriteImports(tf.Dir, keep); err != nil {
			return res, err
		}
	}
	return res, fmt.Errorf("terraform kept failing after %d rounds", maxPlanRounds)
}

// splitDropped separates objects terraform couldn't read from those the provider can't write as configuration.
func (r ExportResult) splitDropped() (unreadable, unsupported []Dropped) {
	for _, d := range r.Dropped {
		if d.Unsupported {
			unsupported = append(unsupported, d)
		} else {
			unreadable = append(unreadable, d)
		}
	}
	return unreadable, unsupported
}

func idIndex(objects []Object) map[string]string {
	ids := make(map[string]string, len(objects))
	for _, o := range objects {
		ids[o.GraphID] = o.Address()
	}
	return ids
}

// attribute splits plan errors into failing import addresses (with a reason) and everything else. An object terraform
// wrote a block for in generated.tf was read: its errors are about that configuration, even when terraform leaves the
// range out (seen with missing required nested attributes), so they go to the rest, pointed at the block. A provider
// error during import often has neither address nor range, so the Graph id in its text is used as a last resort.
func attribute(diags []Diagnostic, importLines map[int]string, ids map[string]string, generated map[string]int) (map[string]string, []Diagnostic) {
	failing := map[string]string{}
	var rest []Diagnostic
	for _, d := range diags {
		if start, ok := generated[d.Address]; ok && d.Address != "" {
			if d.File == "" {
				d.File, d.Line = generatedFile, start
			}
			rest = append(rest, d)
			continue
		}
		addr := d.Address
		if addr == "" && filepath.Base(d.File) == importFile {
			addr = importLines[d.Line]
		}
		if addr == "" && d.File == "" {
			addr = addressFromText(d.Summary+" "+d.Detail, ids)
		}
		if addr != "" && filepath.Base(d.File) != generatedFile {
			if _, seen := failing[addr]; !seen {
				failing[addr] = reason(d)
			}
			continue
		}
		rest = append(rest, d)
	}
	return failing, rest
}

// generatedBlocks maps the address of every resource in generated.tf to the line its block starts on.
func generatedBlocks(dir string) map[string]int {
	data, err := os.ReadFile(filepath.Join(dir, generatedFile))
	if err != nil {
		return nil
	}
	blocks := map[string]int{}
	for _, s := range resourceStarts(string(data)) {
		blocks[s.address] = s.line
	}
	return blocks
}

func addressFromText(text string, ids map[string]string) string {
	best := ""
	for id := range ids { // the longest matching id wins (some ids contain others)
		if len(id) > len(best) && strings.Contains(text, id) {
			best = id
		}
	}
	return ids[best]
}

func nonGenerated(diags []Diagnostic) []Diagnostic {
	var out []Diagnostic
	for _, d := range diags {
		if filepath.Base(d.File) != generatedFile {
			out = append(out, d)
		}
	}
	return out
}

func reason(d Diagnostic) string {
	detail := firstLine(d.Detail)
	if detail == "" || strings.EqualFold(detail, d.Summary) {
		return d.Summary
	}
	return d.Summary + ": " + detail
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if l, _, ok := strings.Cut(s, "\n"); ok {
		s = l
	}
	if len(s) > 220 {
		s = s[:220] + "…"
	}
	return s
}
