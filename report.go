package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const reportFile = "TUNEFORMER_REPORT.md"

// Report collects the outcome of a run for the terminal summary and TUNEFORMER_REPORT.md.
type Report struct {
	Started  time.Time
	Provider ProviderSource
	Types    []TypeResult
	Export   ExportResult
	Post     PostResult
	Validate []Diagnostic
	Restored int     // empty strings put back after the plan of the export
	Drift    []Drift // what the first plan would still change
	DryRun   bool
}

func (r Report) exportedByType() map[string]int {
	n := map[string]int{}
	for _, o := range r.Export.Objects {
		n[o.Type.TfType]++
	}
	return n
}

// Print shows the summary on the terminal.
// PrintInventory shows what was found and exported, per resource type.
func (r Report) PrintInventory(u *UI) {
	exported := r.exportedByType()
	u.Section("Inventory")
	for _, t := range r.Types {
		switch {
		case t.Err != nil:
			u.Row(t.Type.TfType, u.fg(warnAmber, "skipped"), PermissionHint(t.Type, t.Err))
		case t.Found == 0:
			u.Row(t.Type.TfType, u.fg(dimGray, "0"), "")
		default:
			n := exported[t.Type.TfType]
			val := u.fg(okGreen, fmt.Sprint(n))
			note := ""
			if r.DryRun {
				val, note = u.fg(okGreen, fmt.Sprint(t.Found)), "discovered"
			} else if n < t.Found {
				val, note = u.fg(warnAmber, fmt.Sprintf("%d/%d", n, t.Found)), "see report for the ones terraform could not read"
			}
			u.Row(t.Type.TfType, val, note)
		}
	}
}

// PrintDone shows the closing summary once the export is saved in dir.
func (r Report) PrintDone(u *UI, dir string) {
	lines := []string{
		u.bold(u.fg(okGreen, "tuneformed ✔")) + u.fg(dimGray, fmt.Sprintf("  in %s", time.Since(r.Started).Round(time.Second))),
		fmt.Sprintf("%s objects exported into %d files", u.fg(okGreen, fmt.Sprint(len(r.Export.Objects))), len(r.Post.Files)),
	}
	unreadable, unsupported := r.Export.splitDropped()
	if len(unreadable) > 0 {
		lines = append(lines, u.fg(warnAmber, fmt.Sprintf("%d objects terraform could not read (listed in the report)", len(unreadable))))
	}
	if len(unsupported) > 0 {
		lines = append(lines, u.fg(warnAmber, fmt.Sprintf("%d objects the provider can't write as configuration (listed in the report)", len(unsupported))))
	}
	if len(r.Post.Redacted) > 0 {
		lines = append(lines, u.fg(warnAmber, fmt.Sprintf("%d secret-looking values redacted", len(r.Post.Redacted))))
	}
	if len(r.Post.Placeholders) > 0 {
		lines = append(lines, u.fg(warnAmber, fmt.Sprintf("%d placeholders for values Intune doesn't have (listed in the report)", len(r.Post.Placeholders))))
	}
	if len(r.Validate) > 0 {
		lines = append(lines, u.fg(warnAmber, fmt.Sprintf("%d terraform validate errors to fix by hand", len(r.Validate))))
	}
	lines = append(lines, "", "Output:  "+u.bold(dir), "Report:  "+filepath.Join(dir, reportFile))
	if logPath != "" {
		lines = append(lines, "Log:     "+u.fg(dimGray, logPath))
	}
	lines = append(lines,
		u.fg(dimGray, "Nothing in Intune was changed. Review before you plan or apply from this folder."))
	fmt.Println()
	u.Box(lines)
}

// Write saves TUNEFORMER_REPORT.md next to the generated files.
func (r Report) Write(dir string) error {
	var b strings.Builder
	exported := r.exportedByType()
	fmt.Fprintf(&b, "# tuneformer export report\n\nGenerated %s with provider `%s`. tuneformer only reads: it lists objects with MS Graph GET calls and runs `terraform plan -generate-config-out`; nothing in Intune was changed and no state was written.\n\n",
		r.Started.Format("2006-01-02 15:04 MST"), r.Provider.Address)
	b.WriteString("Treat every file as a first draft: review names, references, secrets and assignments before you manage real objects with it.\n\n")
	b.WriteString("## Inventory\n\n| Resource type | Discovered | Exported | Note |\n| :-- | --: | --: | :-- |\n")
	for _, t := range r.Types {
		note := ""
		if t.Err != nil {
			note = PermissionHint(t.Type, t.Err)
		}
		if len(t.Skipped) > 0 {
			note = strings.TrimSpace(fmt.Sprintf("%s %d left out on purpose", note, len(t.Skipped)))
		}
		fmt.Fprintf(&b, "| `microsoft365wp_%s` | %d | %d | %s |\n", t.Type.TfType, t.Found+len(t.Skipped), exported[t.Type.TfType], mdEscape(note))
	}
	unreadable, unsupported := r.Export.splitDropped()
	writeList(&b, "Objects terraform could not read", "They are left out of the export; usually the provider does not support that object's subtype.",
		droppedLines(unreadable))
	writeList(&b, "Objects the provider can't write as configuration", "They are left out of the export: the provider has no settings block for their Graph type (or can only read it), so no value would make their configuration valid. Keep managing them in the Intune admin center.",
		droppedLines(unsupported))
	writeList(&b, "Objects left out on purpose", "tuneformer did not export these, as the provider cannot manage them.",
		func() []string {
			var out []string
			for _, t := range r.Types {
				for _, s := range t.Skipped {
					out = append(out, fmt.Sprintf("`microsoft365wp_%s` %s (id `%s`): %s", t.Type.TfType, mdEscape(oneLine(s.Name)), s.ID, mdEscape(s.Reason)))
				}
			}
			return out
		}())
	writeList(&b, "Redacted values", "Replaced with `REDACTED-BY-TUNEFORMER`; set them from your secret store (rerun with `-keep-secrets` to keep them).", tick(r.Post.Redacted))
	writeList(&b, "Sensitive attributes", "MS Graph does not return these; terraform wrote them as `null # sensitive`.", tick(r.Post.Sensitive))
	writeList(&b, "Placeholders to fill in", "Intune has no value for these required arguments, or keeps it (app packages). tuneformer filled in `"+placeholderString+"` (or 0, false, `[]`) and added them to the resource's `lifecycle.ignore_changes` so a plan doesn't send them. Set real values before you remove them from `ignore_changes`.", tick(r.Post.Placeholders))
	writeList(&b, "Generated config problems", "Terraform found these in the generated configuration.", diagLines(unsolved(r.Export.ConfigErrs, r.Post.Placeholders)))
	writeList(&b, "terraform validate errors", "", diagLines(r.Validate))
	writeList(&b, "Changes the first plan would show", "tuneformer planned the finished export: these imported objects would still be changed by the first apply, as their configuration differs from what Intune holds (usually a provider default for a value Intune has never set). Check each before you apply; set the value Intune has in the configuration if the change isn't wanted.", driftLines(r.Drift))
	writeList(&b, "Files that move together", "Each type is a pair of files, `<type>.tf` and `<type>_import.tf`, so you can move Intune into Terraform one type at a time. These types refer to others: move the files of the types they refer to as well, or replace those references with the ids from the import files.", dependencyLines(r.Post.DependsOn))
	writeList(&b, "Next steps", "", nextSteps(r.Validate))
	fmt.Fprintf(&b, "\n## Files\n\n")
	names := make([]string, 0, len(r.Post.Files))
	for n := range r.Post.Files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		fmt.Fprintf(&b, "- `%s`: %d resources\n", n, r.Post.Files[n])
	}
	for _, n := range r.Post.ImportFiles {
		fmt.Fprintf(&b, "- `%s`: its import blocks (only needed for the first apply)\n", n)
	}
	fmt.Fprintf(&b, "- `provider.tf`: provider, credentials from `ARM_*` environment variables\n\n%d null attributes removed, %d Graph ids rewritten into references.\n",
		r.Post.NullsGone, r.Post.References)
	return os.WriteFile(filepath.Join(dir, reportFile), []byte(b.String()), 0o644)
}

// dependencyLines lists, per type, the other types its configuration refers to.
func dependencyLines(deps map[string]map[string]bool) []string {
	var out []string
	for from, tos := range deps {
		var names []string
		for to := range tos {
			names = append(names, "`"+to+"`")
		}
		sort.Strings(names)
		out = append(out, fmt.Sprintf("`%s` refers to %s", from, strings.Join(names, ", ")))
	}
	sort.Strings(out)
	return out
}

// unsolved drops the "missing required attribute" problems that a placeholder filled in.
func unsolved(diags []Diagnostic, placeholders []string) []Diagnostic {
	filled := map[string]bool{}
	for _, p := range placeholders {
		if i := strings.LastIndex(p, " "); i >= 0 {
			filled[p[i+1:]] = true
		}
	}
	var out []Diagnostic
	for _, d := range diags {
		m := missingRequired.FindStringSubmatch(d.Detail)
		if d.Summary == "Missing Configuration for Required Attribute" && m != nil && filled[m[1]] {
			continue
		}
		out = append(out, d)
	}
	return out
}

var missingRequired = regexp.MustCompile(`value for the ([\w.]+) attribute`)

func writeList(b *strings.Builder, title, intro string, items []string) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintf(b, "\n## %s (%d)\n\n", title, len(items))
	if intro != "" {
		b.WriteString(intro + "\n\n")
	}
	for _, it := range items {
		b.WriteString("- " + it + "\n")
	}
}

func tick(items []string) []string {
	out := make([]string, len(items))
	for i, s := range items {
		addr, attr, _ := strings.Cut(s, " ")
		out[i] = fmt.Sprintf("`%s`: `%s`", addr, attr)
	}
	return out
}

func diagLines(diags []Diagnostic) []string {
	var out []string
	for _, d := range diags {
		loc := ""
		if d.File != "" {
			loc = fmt.Sprintf(" (%s:%d)", filepath.Base(d.File), d.Line)
		}
		out = append(out, mdEscape(reason(d))+loc)
	}
	return out
}

func droppedLines(dropped []Dropped) []string {
	var out []string
	for _, d := range dropped {
		out = append(out, fmt.Sprintf("`%s` (%s, id `%s`): %s", d.Object.Address(), mdEscape(oneLine(d.Object.Name)), d.Object.GraphID, mdEscape(d.Reason)))
	}
	return out
}

func mdEscape(s string) string { return strings.ReplaceAll(s, "|", "\\|") }

// nextSteps turns the common validate errors into instructions.
func nextSteps(diags []Diagnostic) []string {
	var steps []string
	seen := map[string]bool{}
	add := func(key, text string) {
		if !seen[key] {
			seen[key] = true
			steps = append(steps, text)
		}
	}
	for _, d := range diags {
		switch {
		case strings.Contains(d.Detail, "source_file") && strings.Contains(d.Detail, "source_sha256"):
			add("win32", "Win32 and other uploaded apps: MS Graph does not return the package. Add `source_file` (path to the .intunewin) and `source_sha256 = filesha256(...)` to each one in `mobile_app.tf`.")
		case strings.HasPrefix(d.Summary, "Missing required argument"):
			add("required", "Some objects (often Intune's built-in defaults, e.g. the default branding profile) leave required attributes empty in MS Graph: fill them in or remove those resources and their import blocks.")
		}
	}
	add("adopt", "To manage a type with Terraform, move its `<type>.tf` and `<type>_import.tf` (and those of the types it refers to) into your Terraform project, run `terraform init` and `terraform plan`, and apply. After that first apply the import blocks do nothing: delete the `_import.tf` files.")
	return steps
}
