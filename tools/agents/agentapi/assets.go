//go:build agentapi

package agentapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// metaExt is the extension of an asset's sidecar ("rock.png.meta"), as
// the bake library writes it.
const metaExt = ".meta"

// maxAssetFiles bounds the files assets.duplicate looks at to find a GUID.
const maxAssetFiles = 100_000

// assetMeta is a .meta sidecar: the four keys the bake library writes, in
// its order (blueprint §7, rules W1 and W3).
type assetMeta struct {
	SchemaVersion int             `json:"schema_version"`
	GUID          uuid.UUID       `json:"guid"`
	Importer      string          `json:"importer,omitempty"`
	Settings      json.RawMessage `json:"settings,omitempty"`
}

// assetsDuplicate serves assets.duplicate (blueprint §15.7, "a scene
// file or .meta is copied by hand ... assets.duplicate mints new IDs";
// rule K8): it copies a source asset of the asset root to a new path
// under a new GUID, so the copy never shares an identity with the
// original. A scene or prefab copy also gets new entity and prefab
// instance IDs, with the references inside it remapped
// ([world.Scene.RemintChecked]); any other asset is copied byte for byte, and its
// .meta keeps its importer and settings.
//
// The .meta is created first, with exclusive create, then the file, also
// exclusively (rule W13), so a watcher never sees the copy without its
// GUID and nothing is overwritten. File work runs on the connection's
// goroutine, not at the App's safe point.
func (p *Plugin) assetsDuplicate(ctx context.Context, _ *conn, params json.RawMessage) (any, error) {
	p.assetFiles.Lock()
	defer p.assetFiles.Unlock()
	p.assetPages = assetPages{}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	prm, err := decode[agent.DuplicateParams](params)
	if err != nil {
		return nil, err
	}
	if p.cfg.AssetRoot == "" {
		return nil, errorf(core.CodeInvalid, "this engine instance has no asset root (headless -agent-asset-root)")
	}
	if prm.Asset == (uuid.UUID{}) {
		return nil, errorf(core.CodeInvalid, "asset: name the GUID of the source asset to copy")
	}
	to, err := assetPath(prm.To)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(p.cfg.AssetRoot)
	if err != nil {
		return nil, errorf(core.CodeInternal, "opening the asset root failed: %v", err)
	}
	defer root.Close()
	guids, err := p.indexAssets(root)
	if err != nil {
		return nil, err
	}
	from, ok := guids[prm.Asset]
	if !ok {
		return nil, errorf(core.CodeNotFound, "no source asset has GUID %s (a sub-asset, such as a glTF's mesh, cannot be copied alone)", prm.Asset)
	}
	if !strings.EqualFold(path.Ext(from), path.Ext(to)) {
		return nil, errorf(core.CodeInvalid, "the copy %q must keep the source's extension %q", to, path.Ext(from))
	}
	src, err := root.ReadFile(from)
	if err != nil {
		return nil, errorf(core.CodeInternal, "reading %s failed: %v", from, err)
	}
	metaSrc, err := root.ReadFile(from + metaExt)
	if err != nil {
		return nil, errorf(core.CodeInternal, "reading %s.meta failed: %v", from, err)
	}
	var meta assetMeta
	if err := json.Unmarshal(metaSrc, &meta); err != nil {
		return nil, errorf(core.CodeInvalid, "%s.meta is malformed: %v", from, err)
	}

	res := &agent.DuplicateResult{Asset: uuid.NewV4(), Path: to, From: from}
	ext := strings.ToLower(path.Ext(to))
	if ext == ".scene" || ext == ".prefab" {
		var types *world.Types
		if err := p.do(ctx, func() error {
			types, _ = p.app.Resource[*world.Types]()
			return nil
		}); err != nil {
			return nil, err
		}
		if types == nil {
			return nil, errorf(core.CodeInvalid, "copying a scene needs the world plugin's component types")
		}
		if src, res.Reminted, err = remintScene(root, guids, src, types); err != nil {
			return nil, err
		}
	}

	meta.GUID = res.Asset
	metaOut, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return nil, errorf(core.CodeInternal, "encoding the .meta failed: %v", err)
	}
	if dir := path.Dir(to); dir != "." {
		if err := root.MkdirAll(dir, 0o755); err != nil {
			return nil, errorf(core.CodeInternal, "creating %s failed: %v", dir, err)
		}
	}
	if err := createExclusive(root, to+metaExt, append(metaOut, '\n')); err != nil {
		return nil, err
	}
	if err := createExclusive(root, to, src); err != nil {
		_ = root.Remove(to + metaExt)
		return nil, err
	}
	return res, nil
}

// assetPath checks a path in the asset root: slash-separated, relative,
// clean, no hidden element, not a .meta.
func assetPath(p string) (string, error) {
	switch {
	case p == "" || len(p) > 255:
		return "", errorf(core.CodeInvalid, "to: a path of 1 to 255 bytes in the asset root")
	case !fs.ValidPath(p) || p == "." || strings.Contains(p, `\`):
		return "", errorf(core.CodeInvalid, "to %q: a clean, relative, slash-separated path", p)
	case strings.HasSuffix(strings.ToLower(p), metaExt):
		return "", errorf(core.CodeInvalid, "to %q: name the asset, not its .meta", p)
	}
	for el := range strings.SplitSeq(p, "/") {
		if strings.HasPrefix(el, ".") {
			return "", errorf(core.CodeInvalid, "to %q: hidden files and directories are not assets", p)
		}
	}
	return p, nil
}

// indexAssets maps the GUID of every .meta in the asset root to its
// source path. Hidden directories (.engine, .git) are skipped, as the
// bake library skips them. It reads only the files that changed since the
// last call. The caller holds assetFiles.
func (p *Plugin) indexAssets(root *os.Root) (map[uuid.UUID]string, error) {
	fsys, guids := root.FS(), &p.assetGUIDs
	guids.Next()
	out := map[uuid.UUID]string{}
	n := 0
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p != "." && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if n++; n > maxAssetFiles {
			return errors.New("too many files")
		}
		if d.IsDir() || !strings.HasSuffix(p, metaExt) {
			return nil
		}
		id, err := guids.Get(root, p, func() (uuid.UUID, error) {
			b, err := fs.ReadFile(fsys, p)
			if err != nil {
				return uuid.UUID{}, err
			}
			var m assetMeta
			if json.Unmarshal(b, &m) != nil {
				return uuid.UUID{}, nil // assetcheck reports it
			}
			return m.GUID, nil
		})
		if err != nil {
			return err
		}
		if id != (uuid.UUID{}) {
			out[id] = strings.TrimSuffix(p, metaExt)
		}
		return nil
	})
	if err != nil {
		return nil, errorf(core.CodeInternal, "reading the asset root failed: %v", err)
	}
	return out, nil
}

// remintScene parses a scene or prefab file, gives it new entity and
// instance IDs with world.Scene.RemintChecked, and returns its canonical form
// and the number of IDs minted. The prefabs it instances are read from
// the asset root by GUID, to remap references into them.
func remintScene(root *os.Root, guids map[uuid.UUID]string, src []byte, types *world.Types) ([]byte, int, error) {
	sc, err := world.ParseScene(src, types, world.SceneMigrations())
	if err != nil {
		return nil, 0, errorf(core.CodeInvalid, "the scene does not parse: %v", err)
	}
	prefab := func(g uuid.UUID) (*world.Scene, bool) {
		p, ok := guids[g]
		if !ok {
			return nil, false
		}
		b, err := root.ReadFile(p)
		if err != nil {
			return nil, false
		}
		ps, err := world.ParseScene(b, types, world.SceneMigrations())
		return ps, err == nil
	}
	prefabIDs := func(g uuid.UUID) ([]uuid.UUID, bool) {
		ps, ok := prefab(g)
		if !ok {
			return nil, false
		}
		flat, _, err := world.Expand(ps, prefab, types)
		if err != nil {
			return nil, false
		}
		ids := make([]uuid.UUID, len(flat.Entities))
		for i, e := range flat.Entities {
			ids[i] = e.ID
		}
		return ids, true
	}
	ids, err := sc.RemintChecked(uuid.NewV4, prefabIDs)
	if err != nil {
		return nil, 0, errorf(core.CodeOf(err), "remapping the copy failed: %v", err)
	}
	out, err := world.MarshalScene(sc, types)
	if err != nil {
		return nil, 0, errorf(core.CodeInternal, "writing the copy failed: %v", err)
	}
	return out, len(ids), nil
}

// createExclusive writes a new file, failing if it exists.
func createExclusive(root *os.Root, name string, data []byte) error {
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return errorf(core.CodeInvalid, "%s already exists; choose another path", name)
	}
	if err != nil {
		return errorf(core.CodeInternal, "creating %s failed: %v", name, err)
	}
	_, err = bytes.NewReader(data).WriteTo(f)
	err = errors.Join(err, f.Sync(), f.Close())
	if err != nil {
		_ = root.Remove(name)
		return errorf(core.CodeInternal, "writing %s failed: %v", name, err)
	}
	return nil
}
