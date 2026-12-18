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

	"github.com/trogonengine/assets/bake"
	"github.com/trogonengine/assets/bake/vfs"

	"github.com/trogonengine/core/contracts/assets"
)

type reference struct {
	from, field string
	id          assets.GUID
}

// Check reads a confined asset tree. It never creates sidecars or opens a
// cache. Unknown game components stay opaque, so entity IDs and UUID-shaped
// labels cannot be mistaken for asset references.
func Check(dir string) ([]bake.Problem, error) {
	return CheckWithImporters(dir, nil)
}

// CheckWithImporters also requires sidecars for any additional inputs
// that a particular delivery command turns into standalone assets.
func CheckWithImporters(dir string, importers []bake.Importer) ([]bake.Problem, error) {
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
			if ext := strings.ToLower(path.Ext(src)); ext == ".glb" || ext == ".gltf" {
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

	// glTF mesh, material and texture IDs belong to outputs, not sidecars.
	// Only pay for a dry import if a document might refer to one.
	if slices.ContainsFunc(refs, func(r reference) bool { return len(owners[r.id]) == 0 }) {
		exact := vfs.New(tree)
		for name, m := range models {
			b, err := read(name)
			if err != nil {
				problem(name, err)
				continue
			}
			in := bake.NewImportContext(name, m.GUID, b, m.Settings, assets.DefaultLimits(), func(p string) ([]byte, error) {
				if err := exact.Check(p); err != nil {
					return nil, err
				}
				return read(p)
			})
			if err := (bake.GLTFImporter{}).Import(context.Background(), in); err != nil {
				problem(name, err)
				continue
			}
			for _, out := range in.Outputs() {
				if out.GUID != m.GUID {
					owners[out.GUID] = append(owners[out.GUID], name)
				}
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
