// Package assetcheck validates a release tree before the baker opens it.
// All files, including referenced scenes and prefabs, belong to one root.
package assetcheck

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/content/assets/bake/vfs"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

type reference struct {
	from, field string
	id          assets.GUID
}

// Check reads a confined asset tree. It never creates sidecars or opens a
// cache. Unknown game components stay opaque, so entity IDs and UUID-shaped
// labels cannot be mistaken for asset references.
func Check(dir string) ([]bake.Problem, error) {
	return check(dir, nil, nil)
}

type dependency struct {
	path string
	id   assets.GUID
}

// Selection describes a bundle of complete source files. Required contains
// referenced output IDs, including generated model sub-assets.
type Selection struct {
	Sources  []string
	Required map[string][]assets.GUID
}

// Plan validates the full tree with the delivery importers. With explicit
// entries it also selects their transitive dependencies. An empty entry
// list leaves the baker's ordinary whole-tree mode in effect.
func Plan(dir string, importers []bake.Importer, entries []string) (Selection, []bake.Problem, error) {
	var graph map[string][]dependency
	if len(entries) != 0 {
		graph = make(map[string][]dependency)
	}
	problems, err := check(dir, importers, graph)
	if err != nil || len(problems) != 0 || graph == nil {
		return Selection{}, problems, err
	}
	sel := Selection{Required: make(map[string][]assets.GUID)}
	seen := make(map[string]bool)
	add := func(name string) {
		if !seen[name] {
			seen[name] = true
			sel.Sources = append(sel.Sources, name)
		}
	}
	for _, name := range entries {
		if _, ok := graph[name]; !ok {
			return Selection{}, nil, fmt.Errorf("unknown asset entry %q", name)
		}
		add(name)
	}
	for i := 0; i < len(sel.Sources); i++ {
		for _, dep := range graph[sel.Sources[i]] {
			add(dep.path)
			sel.Required[dep.path] = append(sel.Required[dep.path], dep.id)
		}
	}
	slices.Sort(sel.Sources)
	return sel, nil, nil
}

// subassets returns the importer of a file whose parts have IDs of their own,
// or nil for any other file.
func subassets(name string) bake.Importer {
	switch strings.ToLower(path.Ext(name)) {
	case ".glb", ".gltf":
		return bake.GLTFImporter{}
	case ".mtlx":
		return bake.MaterialXImporter{}
	}
	return nil
}

// importOnly hides that an importer can list its outputs, so that
// [bake.ListOutputs] imports the source.
type importOnly struct{ bake.Importer }

func check(dir string, importers []bake.Importer, graph map[string][]dependency) ([]bake.Problem, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	tree := root.FS()
	problems, err := bake.Check(tree, importers)
	if err != nil {
		return nil, err
	}
	// PathProblems reports a case collision once, on the later spelling.
	// Every source under either spelling can disappear on another platform.
	badPaths := make(map[string]string)
	for _, p := range problems {
		badPaths[vfs.FoldKey(strings.TrimSuffix(p.Path, bake.MetaExt))] = p.Path
	}
	types, err := bake.SceneReferenceTypes()
	if err != nil {
		return nil, err
	}
	read := func(name string) ([]byte, error) {
		f, err := tree.Open(name)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		limit := assets.DefaultLimits().MaxFileBytes
		b, err := io.ReadAll(io.LimitReader(f, limit+1))
		if int64(len(b)) > limit {
			return nil, assets.ErrLimit
		}
		return b, err
	}
	owners := map[assets.GUID][]string{}
	models := map[string]*bake.Meta{}
	var refs []reference
	problem := func(name string, err error) { problems = append(problems, bake.Problem{Path: name, Msg: err.Error()}) }
	err = fs.WalkDir(tree, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name != "." && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		ext := strings.ToLower(path.Ext(name))
		switch ext {
		case ".scene", ".prefab", ".material", bake.MetaExt:
		default:
			return nil
		}
		if !d.Type().IsRegular() {
			problem(name, fmt.Errorf("expected a regular file"))
			return nil
		}
		b, err := read(name)
		if err != nil {
			problem(name, err)
			return nil
		}
		switch ext {
		case bake.MetaExt:
			meta, err := bake.ParseMeta(b)
			if err != nil {
				return nil
			} // already diagnosed by bake.Check
			src := strings.TrimSuffix(name, bake.MetaExt)
			if info, err := fs.Stat(tree, src); err != nil || !info.Mode().IsRegular() {
				return nil
			}
			owners[meta.GUID] = append(owners[meta.GUID], src)
			if graph != nil {
				graph[src] = nil
			}
			if subassets(src) != nil {
				models[src] = meta
			}
		default:
			var links []bake.AssetReference
			if ext == ".material" {
				links, err = bake.MaterialReferences(b)
			} else {
				links, err = bake.SceneReferences(types, b)
			}
			if err != nil {
				problem(name, err)
				return nil
			}
			for _, link := range links {
				refs = append(refs, reference{name, link.Field, link.GUID})
			}

		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	// The IDs of glTF meshes, materials and textures and of the further
	// materials of a MaterialX document belong to outputs, not sidecars.
	// Only read the documents if something might refer to one.
	missing := func(r reference) bool { return len(owners[r.id]) == 0 }
	if slices.ContainsFunc(refs, missing) {
		exact := vfs.New(tree)
		// list adds the parts of a document to the owners.
		list := func(name string, imp bake.Importer) (maybe []assets.GUID) {
			b, err := read(name)
			if err != nil {
				problem(name, err)
				return nil
			}
			m := models[name]
			in := bake.NewImportContext(name, m.GUID, b, m.Settings, assets.DefaultLimits(), func(p string) ([]byte, error) {
				if err := exact.Check(p); err != nil {
					return nil, err
				}
				return read(p)
			})
			parts, err := bake.ListOutputs(context.Background(), imp, in)
			if err != nil {
				problem(name, err)
				return nil
			}
			for _, g := range parts.Sure {
				if !slices.Contains(owners[g], name) {
					owners[g] = append(owners[g], name)
				}
			}
			return parts.Maybe
		}
		maybe := map[assets.GUID]string{}
		for name := range models {
			for _, g := range list(name, subassets(name)) {
				maybe[g] = name
			}
		}
		// Only a real import tells whether such a part is there. It is slow,
		// and hardly anything refers to one.
		imported := map[string]bool{}
		for _, r := range refs {
			if name := maybe[r.id]; name != "" && !imported[name] && missing(r) {
				imported[name] = true
				list(name, importOnly{subassets(name)})
			}
		}
	}
	dependents := map[string][]reference{}
	for _, r := range refs {
		paths := owners[r.id]
		switch len(paths) {
		case 0:
			problem(r.from, fmt.Errorf("%s refers to missing asset %s", r.field, r.id))
		case 1:
			src := paths[0]
			for part := src; part != "."; part = path.Dir(part) {
				if invalid, ok := badPaths[vfs.FoldKey(part)]; ok {
					src = strings.TrimSuffix(invalid, bake.MetaExt)
					break
				}
			}
			dependents[src] = append(dependents[src], r)
			if graph != nil {
				graph[r.from] = append(graph[r.from], dependency{src, r.id})
			}
		default:
			slices.Sort(paths)
			problem(r.from, fmt.Errorf("%s refers to ambiguous asset %s in %s", r.field, r.id, strings.Join(paths, ", ")))
		}
	}
	// Propagate a failed material or prefab to every dependent document.
	// Visit each source once, including when scenes link to one another.
	seen := map[string]bool{}
	for i := 0; i < len(problems); i++ {
		src := strings.TrimSuffix(problems[i].Path, bake.MetaExt)
		if seen[src] {
			continue
		}
		seen[src] = true
		for _, r := range dependents[src] {
			problem(r.from, fmt.Errorf("%s depends on invalid %s (%s)", r.field, src, r.id))
		}
	}
	slices.SortFunc(problems, func(a, b bake.Problem) int {
		if c := strings.Compare(a.Path, b.Path); c != 0 {
			return c
		}
		return strings.Compare(a.Msg, b.Msg)
	})
	return problems, nil
}
