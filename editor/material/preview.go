package material

import (
	"encoding/json/v2"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/trogonengine/trogon/assets/bake"
	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/core/contracts/gfx"
)

// PreviewTextures resolves the same source GUIDs and import settings as
// the baker. Source paths remain confined to the project root.
func (d *Document) PreviewTextures() (map[assets.GUID]gfx.TextureData, error) {
	m := d.Values()
	want := map[assets.GUID]bool{}
	for _, id := range m.Dependencies() {
		want[id] = true
	}
	if len(want) == 0 {
		return nil, nil
	}
	root, err := os.OpenRoot(d.root)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	result := map[assets.GUID]gfx.TextureData{}
	err = fs.WalkDir(root.FS(), "assets", func(name string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !e.Type().IsRegular() || !strings.HasSuffix(name, bake.MetaExt) {
			return nil
		}
		data, err := root.ReadFile(name)
		if err != nil {
			return err
		}
		meta, err := bake.ParseMeta(data)
		if err != nil || !want[meta.GUID] {
			return nil
		}
		if _, ok := result[meta.GUID]; ok {
			return fmt.Errorf("duplicate texture GUID %s", meta.GUID)
		}
		var options bake.TextureSettings
		if len(meta.Settings) > 0 {
			if err = json.Unmarshal(meta.Settings, &options); err != nil {
				return err
			}
		}
		path := strings.TrimSuffix(name, bake.MetaExt)
		data, err = root.ReadFile(path)
		if err != nil {
			return err
		}
		lim := assets.DefaultLimits()
		rgba, w, h, err := bake.DecodeImage(data, lim)
		if err != nil {
			return err
		}
		// Avoid compressing on the editor draw thread.
		options.Compression = "none"
		if options.MaxSize == 0 || options.MaxSize > 1024 {
			options.MaxSize = 1024
		}
		tex, _, err := bake.BakeTexture(path, rgba, w, h, options, lim)
		if err != nil {
			return err
		}
		result[meta.GUID] = tex.TextureData()
		return nil
	})
	if err != nil {
		return nil, err
	}
	for id := range want {
		if _, ok := result[id]; !ok {
			return nil, fmt.Errorf("missing texture %s", id)
		}
	}
	return result, nil
}

// SetFilm sets the thin film over the surface: its strength, its index of
// refraction and its thickness in nanometres. No strength removes it.
func (d *Document) SetFilm(strength, ior, thickness float32) error {
	f := d.history[d.cursor]
	if strength == 0 {
		ior, thickness = 0, 0
	}
	f.Optics.Film, f.Optics.FilmIOR, f.Optics.FilmThickness = strength, ior, thickness
	return d.edit("Thin film", f)
}

// Surface returns the surface settings that the file holds itself. Those of
// Values also have the nodes that the graph compiles to.
func (d *Document) Surface() gfx.SurfaceGraph {
	if s := d.history[d.cursor].Surface; s != nil {
		return *s
	}
	return gfx.SurfaceGraph{}
}

func (d *Document) SetSurface(s *gfx.SurfaceGraph) error {
	f := d.history[d.cursor]
	f.Surface = s
	return d.edit("Surface mapping", f)
}
