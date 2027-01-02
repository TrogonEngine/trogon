package staticlight

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/surfaces"
)

// Read loads a Studio lightmap bundle. Neither the mesh nor the textures
// depend on resource handles from the editor session.
func Read(src io.Reader) (Result, error) {
	var b Result
	if err := json.NewDecoder(src).Decode(&b); err != nil {
		return Result{}, err
	}
	return b, b.validate()
}

func (b Result) validate() error {
	size := b.Maps.Energy.Width
	for _, m := range []*gfx.TextureData{&b.Maps.Energy, &b.Maps.Direction} {
		if size < 4 || size > 4096 || m.Width != size || m.Height != size || m.Format != gfx.FormatRGBA8Unorm || len(m.Mips) != 1 || len(m.Mips[0]) != int(size*size)*4 {
			return fmt.Errorf("staticlight: invalid lightmap")
		}
	}
	if b.Mesh == nil || b.Mesh.Format != gfx.MeshPosNormalUVTangentUV1Color || len(b.Mesh.Indices) == 0 {
		return fmt.Errorf("staticlight: missing receiver with UV1")
	}
	stats, err := surfaces.Inspect(b.Mesh, true, int(size), int(size))
	if err != nil {
		return err
	}
	if stats.Degenerate+stats.CollapsedUV+stats.Outside+stats.InvalidNormals > 0 {
		return fmt.Errorf("staticlight: invalid chart geometry")
	}
	return nil
}

// Resources owns all handles for one baked receiver.
type Resources struct {
	Mesh              gfx.MeshID
	Material          gfx.MaterialID
	Energy, Direction gfx.TextureID
	renderer          gfx.Renderer
}

// Upload creates a mesh and a PBR material with the baked UV1 textures.
// Keep the returned resources alive while drawing any of the submeshes.
func (b Result) Upload(r gfx.Renderer, base gfx.MaterialDesc) (*Resources, error) {
	if err := b.validate(); err != nil {
		return nil, err
	}
	u := &Resources{renderer: r}
	var err error
	if u.Mesh, err = r.CreateMesh(b.Mesh); err == nil {
		u.Energy, err = r.UploadTexture(&b.Maps.Energy)
	}
	if err == nil {
		u.Direction, err = r.UploadTexture(&b.Maps.Direction)
	}
	if err == nil {
		err = surfaces.BindLightmap(&base, u.Energy, u.Direction)
	}
	if err == nil {
		u.Material, err = r.CreateMaterial(&base)
	}
	if err != nil {
		return nil, errors.Join(err, u.Close())
	}
	return u, nil
}

// Close releases the material before its textures. Call on the render thread.
func (u *Resources) Close() error {
	var err error
	if u.Material != 0 {
		err = u.renderer.DestroyMaterial(u.Material)
	}
	for _, tex := range []gfx.TextureID{u.Energy, u.Direction} {
		if tex != 0 {
			err = errors.Join(err, u.renderer.DestroyTexture(tex))
		}
	}
	if u.Mesh != 0 {
		err = errors.Join(err, u.renderer.DestroyMesh(u.Mesh))
	}
	*u = Resources{}
	return err
}
