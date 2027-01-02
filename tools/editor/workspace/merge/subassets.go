package merge

import (
	"context"
	"encoding/binary"
	"encoding/json/jsontext"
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

func validSource(name string) bool {
	return fs.ValidPath(name) && !strings.ContainsAny(name, "\\:\x00") && !strings.HasPrefix(name, ".") && !strings.Contains(name, "/.") && !strings.HasSuffix(strings.ToLower(name), bake.MetaExt)
}

// No manifest, bake cache or working-tree sidecar is consulted.
func referencedSides(ctx context.Context, roots [2]*os.Root, source string, metas [2]*bake.Meta, referenced func(assets.GUID) bool) ([2]bool, error) {
	var used [2]bool
	if source != "" && !validSource(source) {
		return used, fs.ErrInvalid
	}
	if referenced == nil {
		return used, nil
	}
	imp := bake.GLTFImporter{}
	model := slices.Contains(imp.Extensions(), strings.ToLower(path.Ext(source)))
	for _, m := range metas {
		if source == "" && (m.Importer == "" || m.Importer == imp.Name()) {
			return used, fmt.Errorf("source path required to identify subassets")
		}
		if m.Importer != "" && (m.Importer == imp.Name()) != model {
			return used, fmt.Errorf("%s: incompatible importer %q", source, m.Importer)
		}
	}
	if err := ctx.Err(); err != nil {
		return used, err
	}
	if !model {
		for i, m := range metas {
			used[i] = referenced(m.GUID)
		}
		return used, ctx.Err()
	}

	// The project can contain authored documents outside assets/. Keep
	// model dependencies rooted at assets/ when scanning a project root.
	name := strings.TrimPrefix(source, "assets/")
	prefix := strings.TrimSuffix(source, name)
	var read func(string) ([]byte, error)
	for i, m := range metas {
		if roots[i] == nil {
			return used, fmt.Errorf("%s (%s): missing revision root: %w", source, m.GUID, fs.ErrInvalid)
		}
		if i == 0 || roots[i] != roots[0] {
			read = modelReader(ctx, roots[i], prefix)
		}
		data, err := read(name)
		if err != nil {
			return used, fmt.Errorf("%s (%s): %w", source, m.GUID, err)
		}
		if !validModelJSON(name, data) {
			return used, fmt.Errorf("%s (%s): %w: invalid model JSON or GLB length", source, m.GUID, assets.ErrCorrupt)
		}
		in := bake.NewImportContext(name, m.GUID, data, m.Settings, assets.DefaultLimits(), read)
		if err := importModel(ctx, in); err != nil {
			return used, fmt.Errorf("%s (%s): %w", source, m.GUID, err)
		}
		for _, out := range in.Outputs() {
			if referenced(out.GUID) {
				used[i] = true
				break
			}
		}
	}
	return used, ctx.Err()
}

// Cache the model, buffers and images together within a single revision.
// A relative URI can name completely different bytes on the other side.
func modelReader(ctx context.Context, root *os.Root, prefix string) func(string) ([]byte, error) {
	files := map[string][]byte{}
	tree := vfs.New(root.FS())
	return func(p string) ([]byte, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !validSource(p) {
			return nil, fs.ErrInvalid
		}
		if b, ok := files[p]; ok {
			return b, nil
		}
		b, err := readModelFile(root, tree, prefix+p)
		if err != nil {
			return nil, err
		}
		files[p] = b
		return b, nil
	}
}

// The importer decodes a single JSON value. A duplicate member or a
// trailing value can hide a second set of meshes during a merge.
func validModelJSON(name string, data []byte) bool {
	if strings.EqualFold(path.Ext(name), ".glb") {
		// GLB stores its total length at byte 8 and the length of the
		// first chunk (JSON) at byte 12. The importer checks its type.
		if len(data) < 20 || binary.LittleEndian.Uint32(data[8:]) != uint32(len(data)) {
			return false
		}
		n := binary.LittleEndian.Uint32(data[12:])
		if n > uint32(len(data)-20) {
			return false
		}
		data = data[20 : 20+n]
	}
	v := jsontext.Value(data)
	return v.Kind() == '{' && v.IsValid()
}

func readModelFile(root *os.Root, tree *vfs.FS, name string) ([]byte, error) {
	for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
		fi, err := root.Lstat(dir)
		if err != nil {
			return nil, err
		}
		if !fi.IsDir() {
			return nil, fmt.Errorf("%s: expected a directory", dir)
		}
	}
	fi, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: expected a regular file", name)
	}
	limit := assets.DefaultLimits().MaxFileBytes
	if fi.Size() > limit {
		return nil, fmt.Errorf("%s: %w", name, assets.ErrLimit)
	}
	f, err := tree.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s: %w", name, assets.ErrLimit)
	}
	return data, err
}

// Match browser import isolation. Never consult partially emitted outputs.
func importModel(ctx context.Context, in *bake.ImportContext) (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("glTF importer panic: %v", v)
		}
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := (bake.GLTFImporter{}).Import(ctx, in); err != nil {
		return err
	}
	return ctx.Err()
}
