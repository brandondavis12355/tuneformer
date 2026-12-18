package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// PostResult reports what post-processing changed, for the summary.
type PostResult struct {
	Files      map[string]int // file name -> resource count
	NullsGone  int
	References int
	Redacted   []string // "address attribute" of each redacted value
	Sensitive  []string // "address attribute" the provider marked sensitive (terraform writes them as null)
	// Placeholders are "address attribute" of required arguments tuneformer filled in (see required.go).
	Placeholders []string
	// DependsOn maps a resource type to the other types its configuration references, so their files move together.
	DependsOn map[string]map[string]bool
	// ImportFiles are the per-type import files (see SplitImports).
	ImportFiles []string
}

// typeOf returns the resource type of an address or reference ("microsoft365wp_mobile_app.x.id" → "mobile_app").
func typeOf(ref string) string {
	t, _, _ := strings.Cut(strings.TrimPrefix(ref, "microsoft365wp_"), ".")
	return t
}

// PostOptions are the inputs post-processing needs besides the generated file.
type PostOptions struct {
	KeepSecrets bool
	Schemas     map[string]resourceSchema // nil: required arguments are left as terraform wrote them
}

var (
	blockStart  = regexp.MustCompile(`^resource "microsoft365wp_(\w+)" "(\w+)" \{`)
	nullLine    = regexp.MustCompile(`^\s*("[^"]+"|[\w-]+)\s*=\s*null\s*$`)
	sensitiveRe = regexp.MustCompile(`^\s*([\w-]+)\s*=\s*null\s*# sensitive`)
	// the attribute name must end in the secret word: password_required_type is a setting, wifi_password is not
	secretLine   = regexp.MustCompile(`(?i)^(\s*)((?:[\w]*_)?(password|secret|pre_shared_key|shared_key|passphrase|private_key|api_key|psk))(\s*=\s*)"(.+)"\s*$`)
	heredocStart = regexp.MustCompile(`<<-?(\w+)\s*$`)
	quotedToken  = regexp.MustCompile(`"([0-9A-Za-z_-]{20,})"`)
)

// redactedValue replaces secret values; a later plan shows a change for them, which is the point: set them by hand.
const redactedValue = `"REDACTED-BY-TUNEFORMER"`

// PostProcess turns terraform's single generated.tf into one file per resource type: it drops null attributes,
// redacts values that look like secrets (unless keepSecrets), and rewrites the Graph ids of other exported objects
// into Terraform references.
func PostProcess(dir string, objects []Object, opt PostOptions) (PostResult, error) {
	res := PostResult{Files: map[string]int{}, DependsOn: map[string]map[string]bool{}}
	data, err := os.ReadFile(filepath.Join(dir, generatedFile))
	if err != nil {
		return res, fmt.Errorf("no generated config: %w", err)
	}
	refs := map[string]string{}
	for _, o := range objects {
		refs[o.GraphID] = o.Address() + ".id"
	}
	byType := map[string][]string{}
	var typeName, address string
	var block []string
	heredoc := ""
	for _, line := range strings.Split(string(data), "\n") {
		if typeName == "" {
			if m := blockStart.FindStringSubmatch(line); m != nil {
				typeName, address, block = m[1], "microsoft365wp_"+m[1]+"."+m[2], []string{line}
			}
			continue // terraform's file header and blank lines between blocks
		}
		block = append(block, processLine(line, address, refs, opt.KeepSecrets, &heredoc, &res)...)
		if line == "}" && heredoc == "" {
			if s, ok := opt.Schemas["microsoft365wp_"+typeName]; ok {
				block = fillRequired(block, address, s, &res)
			}
			byType[typeName] = append(byType[typeName], strings.Join(block, "\n"))
			typeName = ""
		}
	}
	for t, blocks := range byType {
		name := t + ".tf"
		body := "# Exported by tuneformer from Intune (read-only). Review before managing anything with it.\n\n" +
			strings.Join(blocks, "\n\n") + "\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			return res, err
		}
		res.Files[name] = len(blocks)
	}
	sort.Strings(res.Redacted)
	sort.Strings(res.Sensitive)
	sort.Strings(res.Placeholders)
	return res, os.Remove(filepath.Join(dir, generatedFile))
}

// processLine returns the line as it should be kept (none when dropped).
func processLine(line, address string, refs map[string]string, keepSecrets bool, heredoc *string, res *PostResult) []string {
	if *heredoc != "" { // heredoc bodies (scripts, JSON) are kept byte for byte
		if strings.TrimSpace(line) == *heredoc {
			*heredoc = ""
		}
		return []string{line}
	}
	if m := heredocStart.FindStringSubmatch(line); m != nil {
		*heredoc = m[1]
		return []string{line}
	}
	if m := sensitiveRe.FindStringSubmatch(line); m != nil {
		res.Sensitive = append(res.Sensitive, address+" "+m[1])
		return []string{line}
	}
	if nullLine.MatchString(line) {
		res.NullsGone++
		return nil
	}
	if !keepSecrets {
		if m := secretLine.FindStringSubmatch(line); m != nil {
			res.Redacted = append(res.Redacted, address+" "+m[2])
			return []string{m[1] + m[2] + m[4] + redactedValue}
		}
	}
	return []string{quotedToken.ReplaceAllStringFunc(line, func(tok string) string {
		ref, ok := refs[strings.Trim(tok, `"`)]
		if !ok || strings.HasPrefix(ref, address+".") || isKeyPosition(line, tok) {
			return tok
		}
		res.References++
		if from, to := typeOf(address), typeOf(ref); from != to {
			if res.DependsOn[from] == nil {
				res.DependsOn[from] = map[string]bool{}
			}
			res.DependsOn[from][to] = true
		}
		return ref
	})}
}

// isKeyPosition is true when the token is a map key ("<id>" = ...), which must stay a literal.
func isKeyPosition(line, tok string) bool {
	i := strings.Index(line, tok)
	rest := strings.TrimSpace(line[i+len(tok):])
	return strings.HasPrefix(rest, "=") && !strings.HasPrefix(rest, "==")
}
