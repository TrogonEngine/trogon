package merge

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// ReferenceSnapshot is an unsaved authored source. Disk and memory both
// count: the user may discard an edit or retain a concurrent disk change.
type ReferenceSnapshot struct {
	Name string
	Data []byte
}

// ProjectReferences returns a lookup for AddedMeta. It scans authored sources,
// never sidecar declarations or editor caches. On failure no partial lookup
// escapes: an unreadable source could reference the other candidate.
func ProjectReferences(ctx context.Context, root *os.Root, live []ReferenceSnapshot) (func(assets.GUID) bool, error) {
	refs := make(references)
	for _, src := range live {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := refs.source(src.Name, src.Data); err != nil {
			return nil, fmt.Errorf("unsaved %s: %w", src.Name, err)
		}
	}
	err := fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if d.IsDir() {
			if name != "." && strings.HasPrefix(d.Name(), ".") {
				return fs.SkipDir
			}
			return nil
		}
		switch strings.ToLower(path.Ext(name)) {
		case ".material", ".scene", ".prefab":
		default:
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s: not a regular source", name)
		}
		f, err := root.Open(name)
		if err != nil {
			return err
		}
		defer f.Close()
		limit := assets.DefaultLimits().MaxFileBytes
		data, err := io.ReadAll(io.LimitReader(f, limit+1))
		if err != nil {
			return err
		}
		if int64(len(data)) > limit {
			return fmt.Errorf("%s: %w", name, assets.ErrLimit)
		}
		if err := refs.source(name, data); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return func(id assets.GUID) bool { return refs[id] }, nil
}

type references map[assets.GUID]bool

func (refs references) source(name string, data []byte) error {
	if err := CheckMarkers(data); err != nil {
		return err
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".material":
		var file bake.MaterialFile
		if err := json.Unmarshal(data, &file, json.RejectUnknownMembers(true)); err != nil {
			return err
		}
		mat, err := file.Material()
		if err != nil {
			return err
		}
		for _, ref := range mat.Textures {
			if !ref.Texture.IsZero() {
				refs[ref.Texture] = true
			}
		}
		return nil
	case ".scene", ".prefab":
	default:
		return fmt.Errorf("unsupported document %q", name)
	}
	// Use the normal scene validator and migrations, with no plugins so
	// every component and override (including missing game types) stays raw.
	doc, err := world.ParseScene(data, world.NewTypes(), world.SceneMigrations())
	if err != nil {
		return err
	}
	entities := func(es []world.SceneEntity) {
		for _, e := range es {
			for _, component := range e.Components {
				refs.fields(component.Name, component.Raw)
			}
		}
	}
	entities(doc.Entities)
	for _, inst := range doc.Instances {
		refs[assets.GUID(inst.Prefab)] = true
		entities(inst.Added)
		for _, ov := range inst.Overrides {
			refs.fields(ov.Component, ov.Raw)
		}
	}
	return nil
}

// Component payloads include opaque game data (e.g. additive room lists).
// Count exact UUID string values, never JSON keys, names, declarations or
// hierarchy links. The input was already validated by ParseScene.
func (refs references) fields(component string, raw jsontext.Value) {
	if component == parent || component == "world.name" {
		return
	}
	d := jsontext.NewDecoder(bytes.NewReader(raw))
	for {
		tok, err := d.ReadToken()
		if err != nil {
			return
		}
		if tok.Kind() != '"' {
			continue
		}
		if k, n := d.StackIndex(d.StackDepth()); k == '{' && n%2 != 0 {
			continue
		}
		s := tok.String()
		if len(s) < 32 {
			continue
		}
		if id, err := assets.ParseGUID(s); err == nil && !id.IsZero() {
			refs[id] = true
		}
	}
}
