package studio

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/panels/material"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/pipeline/meshshader"
)

// Fit the complete mesh, including off-centre pivots, inside a reverse-Z
// orthographic view. Render on the asset worker so device startup never
// stalls the editor's drawing thread.
func (e *studio) exportMeshPreview() {
	if e.none() {
		e.fail(errors.New("select a mesh to preview"))
		return
	}
	n := e.current()
	meshes := &e.view.meshes
	entry := meshes.get(n.mesh.Mesh)
	if !entry.ok {
		e.fail(errors.New("select a loaded mesh"))
		return
	}
	src, ok := meshes.reg.Mesh(entry.h)
	if !ok {
		e.fail(errors.New("mesh is unavailable"))
		return
	}
	data, err := src.MeshData()
	if err != nil {
		e.fail(err)
		return
	}
	tint := n.mesh.Color
	e.savePreview(n.id.String(), func() (*image.NRGBA, error) {
		return meshshader.Draw(&data, meshPreviewView(&data, tint))
	})
}

// Snapshot geometry on the editor thread. Keep one owned vertex and index
// array per asset, even if hundreds of objects share the same mesh. Each
// instance here represents the whole mesh, before splitting into submeshes.
func (e *studio) rigidObjects(staticOnly bool) (map[gfx.MeshID]*gfx.MeshData, []gfx.Instance, gfx.DirectionalLight) {
	meshes := &e.view.meshes
	ids := make(map[uuid.UUID]gfx.MeshID)
	data := make(map[gfx.MeshID]*gfx.MeshData)
	var objects []gfx.Instance
	sun, rotation := e.view.stageSun, e.view.stageRotation
	for _, n := range e.nodes {
		if n.hidden {
			continue
		}
		if n.sun != nil && !n.sun.Moon {
			sun, rotation = *n.sun, n.pose.Rotation
		}
		key := n.mesh.Mesh
		if key == (uuid.UUID{}) || (staticOnly && n.dynamic) {
			continue
		}
		id, seen := ids[key]
		if !seen {
			ids[key] = 0
			entry := meshes.get(key)
			if !entry.ok {
				continue
			}
			src, ok := meshes.reg.Mesh(entry.h)
			if !ok || src.Baked != nil || len(src.Morphs) != 0 {
				continue
			}
			m, err := src.MeshData()
			if err != nil || len(m.Skin) != 0 {
				continue
			}
			id = gfx.MeshID(len(data) + 1)
			ids[key], data[id] = id, &m
		}
		if id == 0 {
			continue
		}
		pos, scale := n.pose.Position, n.pose.Scale
		model := mgl32.Translate3D(pos[0], pos[1], pos[2]).Mul4(n.pose.Rotation.Mat4()).Mul4(mgl32.Scale3D(scale[0], scale[1], scale[2]))
		color := n.mesh.Color
		if color == (mgl32.Vec4{}) {
			color = mgl32.Vec4{.7, .7, .7, 1}
		}
		objects = append(objects, gfx.Instance{Mesh: id, Entity: n.id, Transform: model, Color: color, Channels: n.mesh.Channels})
	}
	return data, objects, gfx.DirectionalLight{
		Direction: rotation.Rotate(vec{0, 0, -1}), Color: sun.Color, Ambient: sun.Ambient, Channels: sun.Channels,
	}
}

func (e *studio) scenePreview(size image.Point) (map[gfx.MeshID]*gfx.MeshData, *gfx.FramePacket) {
	data, objects, sun := e.rigidObjects(false)
	limit := max(2048, size.X, size.Y)
	view := gfx.View{Width: uint32(max(1, size.X*2048/limit)), Height: uint32(max(1, size.Y*2048/limit))}
	p := &gfx.FramePacket{Views: []gfx.View{view}, Sun: sun}
	e.view.bend(p)
	e.viewportLighting(&p.Sun, &p.Environment)
	for _, in := range objects {
		for i := range max(1, len(data[in.Mesh].Submeshes)) {
			in.Submesh = uint32(i)
			p.Instances = append(p.Instances, in)
		}
	}
	return data, p
}

func (e *studio) exportScenePreview() {
	data, packet := e.scenePreview(e.viewRect(e.size).Size())
	if len(data) == 0 {
		e.fail(errors.New("no visible rigid meshes are loaded"))
		return
	}
	e.savePreview("scene", func() (*image.NRGBA, error) {
		w, h := int(packet.Views[0].Width), int(packet.Views[0].Height)
		scene, err := meshshader.NewScene(w, h, data)
		if err != nil {
			return nil, err
		}
		defer scene.Close()
		dst := image.NewNRGBA(image.Rect(0, 0, w, h))
		return dst, scene.Render(packet, 0, dst)
	})
}

func (e *studio) savePreview(name string, draw func() (*image.NRGBA, error)) {
	e.openAssetPanel()
	if e.assetPanel == nil || e.library == nil {
		e.fail(errors.New("preview export needs a project with an asset library"))
		return
	}
	out := filepath.Join(".author", "previews", fmt.Sprintf("%s-%d.png", name, time.Now().UnixNano()))
	e.assetJob("Rendering mesh preview…", func(ctx context.Context, root *os.Root, res *assetResult, _ func(assetStep)) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		picture, err := draw()
		if errors.Is(err, gfx.ErrUnsupported) {
			return errors.New("this preview needs Vulkan 1.3 and VK_EXT_mesh_shader")
		}
		if err != nil {
			return err
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		for i, v := range picture.Pix {
			if i%4 != 3 {
				picture.Pix[i] = material.SRGB(float32(v) / 255)
			}
		}
		if err = saveRenderAsset(root, out, func(w io.Writer) error { return png.Encode(w, picture) }); err != nil {
			return err
		}
		res.note = "Saved " + out
		return nil
	})
}

func meshPreviewView(m *gfx.MeshData, tint mgl32.Vec4) meshshader.View {
	rotate := mgl32.HomogRotate3DX(.38).Mul4(mgl32.HomogRotate3DY(-.65))
	var lo, hi mgl32.Vec3
	for i := 0; i+2 < len(m.Vertices); i += m.Format.Floats() {
		p := rotate.Mul4x1(mgl32.Vec3(m.Vertices[i : i+3]).Vec4(1)).Vec3()
		for k := range p {
			if i == 0 || lo[k] > p[k] {
				lo[k] = p[k]
			}
			if i == 0 || hi[k] < p[k] {
				hi[k] = p[k]
			}
		}
	}
	center, span := lo.Add(hi).Mul(.5), hi.Sub(lo)
	xy := 1.8 / max(span[0], span[1], 1e-6)
	scale := mgl32.Scale3D(xy, xy, .9/max(span[2], 1e-6))
	transform := mgl32.Translate3D(0, 0, .5).Mul4(scale).Mul4(mgl32.Translate3D(-center[0], -center[1], -center[2])).Mul4(rotate)
	return meshshader.View{Width: 512, Height: 512, Transform: transform, Tint: tint, Light: rotate.Transpose().Mul4x1(mgl32.Vec4{-.4, .7, .55, 0}).Vec3()}
}
