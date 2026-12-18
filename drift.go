package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// After post-processing, tuneformer plans the finished export once more: a faithful export plans as imports with
// no changes. terraform's -generate-config-out writes an empty string as null, so a "" that Intune holds is lost and
// the provider default (or null) would be written on the first apply; those are put back. Whatever else the plan
// would change is listed in the report.

// Drift is one exported resource the first plan would still change.
type Drift struct {
	Address string
	Paths   []string // attribute paths, e.g. windows10_esp.custom_error_message
}

// planChange is the part of `terraform show -json` tuneformer reads.
type planChange struct {
	Address string `json:"address"`
	Change  struct {
		Actions      []string `json:"actions"`
		Before       any      `json:"before"`
		After        any      `json:"after"`
		AfterUnknown any      `json:"after_unknown"`
	} `json:"change"`
}

// PlanChanges plans the project into a plan file in scratch (outside the export, as the plan holds every value
// terraform read) and returns the resources it would update or replace. Like every plan here, it writes no state.
func (t Terraform) PlanChanges(ctx context.Context, scratch string) ([]planChange, error) {
	file := filepath.Join(scratch, "export.tfplan")
	defer os.Remove(file)
	if out, err := t.run(ctx, "plan", "-input=false", "-lock=false", "-no-color", "-out="+file); err != nil {
		return nil, fmt.Errorf("terraform plan of the export failed:\n%s", tail(out, 10))
	}
	out, err := t.run(ctx, "show", "-json", file)
	if err != nil {
		return nil, fmt.Errorf("terraform show failed:\n%s", tail(out, 5))
	}
	var plan struct {
		ResourceChanges []planChange `json:"resource_changes"`
	}
	if err := json.Unmarshal(out, &plan); err != nil {
		return nil, fmt.Errorf("reading the plan: %w", err)
	}
	var changes []planChange
	for _, rc := range plan.ResourceChanges {
		for _, a := range rc.Change.Actions {
			if a == "update" || a == "delete" || a == "create" {
				changes = append(changes, rc)
				break
			}
		}
	}
	return changes, nil
}

// attrDiff is one attribute a plan changes; Path holds attribute names and list indexes.
type attrDiff struct {
	Path          []any
	Before, After any
	Unknown       bool
}

func (d attrDiff) String() string {
	var b strings.Builder
	for _, s := range d.Path {
		switch s := s.(type) {
		case string:
			if b.Len() > 0 {
				b.WriteByte('.')
			}
			b.WriteString(s)
		case int:
			fmt.Fprintf(&b, "[%d]", s)
		}
	}
	return b.String()
}

// diffValues lists the leaves that differ between before and after. Lists of different lengths count as one change.
func diffValues(path []any, before, after, unknown any) []attrDiff {
	if u, ok := unknown.(bool); ok && u {
		return []attrDiff{{Path: path, Before: before, Unknown: true}}
	}
	switch b := before.(type) {
	case map[string]any:
		a, ok := after.(map[string]any)
		if !ok {
			break
		}
		um, _ := unknown.(map[string]any)
		keys := map[string]bool{}
		for k := range b {
			keys[k] = true
		}
		for k := range a {
			keys[k] = true
		}
		names := make([]string, 0, len(keys))
		for k := range keys {
			names = append(names, k)
		}
		sort.Strings(names)
		var out []attrDiff
		for _, k := range names {
			out = append(out, diffValues(appendPath(path, k), b[k], a[k], um[k])...)
		}
		return out
	case []any:
		a, ok := after.([]any)
		if !ok || len(a) != len(b) {
			break
		}
		ul, _ := unknown.([]any)
		var out []attrDiff
		for i := range b {
			var u any
			if i < len(ul) {
				u = ul[i]
			}
			out = append(out, diffValues(appendPath(path, i), b[i], a[i], u)...)
		}
		return out
	}
	if jsonEqual(before, after) {
		return nil
	}
	return []attrDiff{{Path: path, Before: before, After: after}}
}

func appendPath(path []any, step any) []any {
	return append(append([]any(nil), path...), step)
}

func jsonEqual(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// lostEmptyString is a diff that only exists because the generated configuration has no "" where Intune does.
func lostEmptyString(d attrDiff) bool {
	if s, ok := d.Before.(string); !ok || s != "" || d.Unknown || len(d.Path) == 0 {
		return false
	}
	_, isName := d.Path[len(d.Path)-1].(string)
	return isName
}

// ReconcileDrift puts back the empty strings the plan says were lost and returns what the plan would still change.
func ReconcileDrift(dir string, changes []planChange) (restored int, drift []Drift, err error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.tf"))
	if err != nil {
		return 0, nil, err
	}
	content := map[string][]string{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return 0, nil, err
		}
		content[f] = strings.Split(string(b), "\n")
	}
	changed := map[string]bool{}
	for _, rc := range changes {
		var left []string
		for _, d := range diffValues(nil, rc.Change.Before, rc.Change.After, rc.Change.AfterUnknown) {
			if lostEmptyString(d) && setEmptyString(content, changed, rc.Address, d.Path) {
				restored++
				continue
			}
			p := d.String()
			if d.Unknown {
				p += " (known after apply)"
			}
			left = append(left, p)
		}
		if len(left) > 0 || len(rc.Change.Actions) != 1 || rc.Change.Actions[0] != "update" {
			drift = append(drift, Drift{Address: rc.Address, Paths: left})
		}
	}
	for f := range changed {
		if err := os.WriteFile(f, []byte(strings.Join(content[f], "\n")), 0o644); err != nil {
			return restored, drift, err
		}
	}
	sort.Slice(drift, func(i, j int) bool { return drift[i].Address < drift[j].Address })
	return restored, drift, nil
}

var resourceLine = regexp.MustCompile(`^resource "([\w-]+)" "([\w-]+)" \{\s*$`)

// setEmptyString writes `name = ""` into the object at path in the resource's block, and reports whether it could.
func setEmptyString(content map[string][]string, changed map[string]bool, address string, path []any) bool {
	for f, lines := range content {
		for i, l := range lines {
			m := resourceLine.FindStringSubmatch(l)
			if m == nil || m[1]+"."+m[2] != address {
				continue
			}
			root, ok := parseBlock(lines, i)
			if !ok {
				return false
			}
			obj := root.find(path[:len(path)-1])
			if obj == nil || obj.kind != objectNode {
				return false
			}
			name := path[len(path)-1].(string)
			for _, c := range obj.children {
				if c.key == name {
					return false // set already; the diff is something else
				}
			}
			indent := leadingSpace(lines[obj.open]) + "  "
			insert := indent + name + ` = ""`
			content[f] = append(lines[:obj.open+1], append([]string{insert}, lines[obj.open+1:]...)...)
			changed[f] = true
			return true
		}
	}
	return false
}

func leadingSpace(s string) string {
	return s[:len(s)-len(strings.TrimLeft(s, " \t"))]
}

type nodeKind int

const (
	leafNode nodeKind = iota
	objectNode
	listNode
)

// hclNode is a line-based view of a block as `terraform fmt` lays it out: objects (`x = {`, or `{` in a list), lists
// (`x = [`) and single-line values.
type hclNode struct {
	kind     nodeKind
	key      string
	open     int
	children []*hclNode
}

var (
	objectOpen = regexp.MustCompile(`^\s*("[^"]*"|[\w-]+)\s*=\s*\{\s*$`)
	listOpen   = regexp.MustCompile(`^\s*("[^"]*"|[\w-]+)\s*=\s*\[\s*$`)
	valueLine  = regexp.MustCompile(`^\s*("[^"]*"|[\w-]+)\s*=`)
	heredocAt  = regexp.MustCompile(`<<-?([A-Z_]+)\s*$`)
)

// parseBlock reads the block that opens at line start.
func parseBlock(lines []string, start int) (*hclNode, bool) {
	root := &hclNode{kind: objectNode, open: start}
	i, ok := parseChildren(lines, start+1, root)
	return root, ok && i <= len(lines)
}

// parseChildren reads the body of n from line i and returns the line after n's closing line.
func parseChildren(lines []string, i int, n *hclNode) (int, bool) {
	for i < len(lines) {
		t := strings.TrimSpace(lines[i])
		switch {
		case t == "}" || t == "}," || t == "]" || t == "],":
			return i + 1, true
		case objectOpen.MatchString(lines[i]):
			c := &hclNode{kind: objectNode, key: strings.Trim(objectOpen.FindStringSubmatch(lines[i])[1], `"`), open: i}
			n.children = append(n.children, c)
			var ok bool
			if i, ok = parseChildren(lines, i+1, c); !ok {
				return i, false
			}
		case listOpen.MatchString(lines[i]):
			c := &hclNode{kind: listNode, key: strings.Trim(listOpen.FindStringSubmatch(lines[i])[1], `"`), open: i}
			n.children = append(n.children, c)
			var ok bool
			if i, ok = parseChildren(lines, i+1, c); !ok {
				return i, false
			}
		case t == "{" && n.kind == listNode:
			c := &hclNode{kind: objectNode, open: i}
			n.children = append(n.children, c)
			var ok bool
			if i, ok = parseChildren(lines, i+1, c); !ok {
				return i, false
			}
		default:
			c := &hclNode{kind: leafNode, open: i}
			if m := valueLine.FindStringSubmatch(lines[i]); m != nil && n.kind == objectNode {
				c.key = strings.Trim(m[1], `"`)
			}
			if n.kind == objectNode || t != "" {
				n.children = append(n.children, c)
			}
			if m := heredocAt.FindStringSubmatch(lines[i]); m != nil {
				for i++; i < len(lines) && strings.TrimSpace(lines[i]) != m[1]; i++ {
				}
			}
			i++
		}
	}
	return i, false
}

// find walks attribute names (objects) and indexes (list elements).
func (n *hclNode) find(path []any) *hclNode {
	cur := n
	for _, step := range path {
		var next *hclNode
		switch s := step.(type) {
		case string:
			if cur.kind != objectNode {
				return nil
			}
			for _, c := range cur.children {
				if c.key == s && c.kind != leafNode {
					next = c
				}
			}
		case int:
			if cur.kind != listNode || s >= len(cur.children) {
				return nil
			}
			next = cur.children[s]
		}
		if next == nil {
			return nil
		}
		cur = next
	}
	return cur
}

// driftLines formats the report list.
func driftLines(drift []Drift) []string {
	out := make([]string, 0, len(drift))
	for _, d := range drift {
		paths := "replaced or created"
		if len(d.Paths) > 0 {
			ps := make([]string, len(d.Paths))
			for i, p := range d.Paths {
				ps[i] = "`" + p + "`"
			}
			paths = strings.Join(ps, ", ")
		}
		out = append(out, fmt.Sprintf("`%s`: %s", d.Address, paths))
	}
	return out
}
