package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
)

// Object is one discovered Intune object, ready to become an import block.
type Object struct {
	Type    ResourceType
	GraphID string
	Name    string
	Label   string // unique Terraform label within its type
	// ImportID is what the import block uses: the Graph id, "<parent id>/<id>" for nested types, or "singleton".
	ImportID string
	// ODataType is Graph's subtype, e.g. "#microsoft.graph.win32LobApp" (empty when Graph didn't send one).
	ODataType string
}

// importID falls back to the Graph id for objects built without one (tests).
func (o Object) importID() string {
	if o.ImportID == "" {
		return o.GraphID
	}
	return o.ImportID
}

// Address is the Terraform address the object is imported to.
func (o Object) Address() string { return "microsoft365wp_" + o.Type.TfType + "." + o.Label }

// TypeResult records what discovery found (or could not read) for one type.
type TypeResult struct {
	Type    ResourceType
	Found   int
	Err     error
	Skipped []SkippedObject // objects left out on purpose
}

// SkippedObject is a listed object tuneformer left out on purpose, with the reason.
type SkippedObject struct {
	ID, Name, Reason string
}

// Discover lists every selected type through Graph. A type that fails (e.g. a missing permission) is recorded and
// discovery carries on, so one 403 never stops the export.
func Discover(ctx context.Context, g *GraphClient, types []ResourceType, progress func(done, total int, label string)) ([]Object, []TypeResult) {
	l := &lister{g: g, cache: map[string][]map[string]any{}, errs: map[string]error{}}
	labelers := map[string]*Labeler{} // per Terraform type, which can come from more than one catalog entry
	var objects []Object
	var results []TypeResult
	for i, rt := range types {
		progress(i, len(types), rt.TfType)
		items, err := l.items(ctx, rt)
		res := TypeResult{Type: rt, Err: err}
		if labelers[rt.TfType] == nil {
			labelers[rt.TfType] = NewLabeler()
		}
		for _, it := range sortedItems(items) {
			if rt.Keep != nil && !rt.Keep(it.obj) {
				continue
			}
			if rt.Skip != nil {
				if why := rt.Skip(it.obj); why != "" {
					res.Skipped = append(res.Skipped, SkippedObject{ID: it.id, Name: it.name, Reason: why})
					continue
				}
			}
			odataType, _ := it.obj["@odata.type"].(string)
			objects = append(objects, Object{Type: rt, GraphID: it.id, ImportID: it.importID, Name: it.name,
				ODataType: odataType, Label: labelers[rt.TfType].Label(it.name, it.id)})
			res.Found++
		}
		results = append(results, res)
	}
	progress(len(types), len(types), "")
	return objects, results
}

// listed is one object as discovery found it.
type listed struct {
	obj                map[string]any
	id, importID, name string
}

// lister lists catalog types through Graph, reading each collection once (device configurations and apps feed
// more than one type).
type lister struct {
	g     *GraphClient
	cache map[string][]map[string]any
	errs  map[string]error
}

func (l *lister) list(ctx context.Context, path string) ([]map[string]any, error) {
	if items, ok := l.cache[path]; ok {
		return items, l.errs[path]
	}
	items, err := l.g.ListAll(ctx, path)
	l.cache[path], l.errs[path] = items, err
	return items, err
}

// items lists one catalog type: a collection, a singleton, or children of every object of a parent collection.
func (l *lister) items(ctx context.Context, rt ResourceType) ([]listed, error) {
	switch {
	case rt.Singleton:
		var obj map[string]any
		err := l.g.Get(ctx, rt.ListPath, &obj)
		var ge *GraphError
		if errors.As(err, &ge) && ge.Status == 404 {
			return nil, nil // not set up in this tenant
		}
		if err != nil {
			return nil, err
		}
		id, _ := obj["id"].(string)
		return []listed{{obj: obj, id: id, importID: "singleton", name: strings.ReplaceAll(rt.TfType, "_", " ")}}, nil
	case rt.Parent != nil:
		parents, err := l.list(ctx, rt.Parent.Path)
		if err != nil {
			return nil, err
		}
		var out []listed
		for _, p := range parents {
			pid, _ := p["id"].(string)
			pname, _ := p[rt.Parent.NameField].(string)
			if pid == "" {
				continue
			}
			children, err := l.list(ctx, rt.Parent.Path+"/"+url.PathEscape(pid)+"/"+rt.Parent.Sub)
			if err != nil {
				return out, err
			}
			for _, c := range children {
				id, _ := c["id"].(string)
				name, _ := c[rt.NameField].(string)
				if name == "" {
					name = "assignment"
				}
				if id != "" {
					out = append(out, listed{obj: c, id: id, importID: pid + "/" + id, name: strings.TrimSpace(pname + " " + name)})
				}
			}
		}
		return out, nil
	}
	items, err := l.list(ctx, rt.ListPath)
	var out []listed
	for _, obj := range items {
		id, _ := obj["id"].(string)
		name, _ := obj[rt.NameField].(string)
		if rt.ImportPrefix != "" {
			name += " (" + strings.TrimSuffix(rt.ImportPrefix, "/") + ")"
		}
		if id != "" {
			out = append(out, listed{obj: obj, id: id, importID: rt.ImportPrefix + id, name: name})
		}
	}
	return out, err
}

// sortedItems orders objects by name, so labels and files are stable between runs.
func sortedItems(items []listed) []listed {
	out := append([]listed(nil), items...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out
}

// PermissionHint explains a failed type in one line, naming the permission it needs on a 403.
func PermissionHint(rt ResourceType, err error) string {
	var ge *GraphError
	if errors.As(err, &ge) {
		switch ge.Status {
		case 403:
			if p := permissionFor(rt); p != "" {
				return "403 forbidden: add the " + p + " application permission (and grant admin consent), or the tenant lacks the feature"
			}
			return "403 forbidden: the app is missing a Graph permission or the tenant lacks the feature/licence"
		case 400:
			return fmt.Sprintf("400 bad request (%s)", ge.Message)
		case 404:
			return "404: not available in this tenant"
		}
	}
	return err.Error()
}
