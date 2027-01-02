package integration_test

import (
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	assetsplugin "github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// TestImpostorReplacesDistantMesh runs the bake, the upload and the switch
// in an application.
func TestImpostorReplacesDistantMesh(t *testing.T) {
	src := assetsplugin.NewMemSource()
	meshG, matG, texG := assets.NewGUID(), assets.NewGUID(), assets.NewGUID()
	mat := assets.DefaultMaterial()
	mat.Textures[assets.SlotBaseColor].Texture = texG
	mat.Features = mat.DerivedFeatures()
	tex := &assets.Texture{Name: "albedo", Format: assets.TexRGBA8SRGB, Width: 1, Height: 1, Mips: [][]byte{{255, 0, 0, 255}}}
	for _, b := range [][]byte{assets.EncodeMesh(meshG, shapes.MeshAsset(shapes.CubeMesh())), assets.EncodeMaterial(matG, &mat), assets.EncodeTexture(texG, tex)} {
		if err := src.Put(b); err != nil {
			t.Fatal(err)
		}
	}
	a := startSceneMode(t, src, "play:room", core.WorldEdit)
	eye := a.spawn(t, 1, uuid.UUID{}, world.IdentityTransform(), func(e world.Entity) {
		if _, err := a.s.Add(e, gfx.CameraComponentID); err != nil {
			t.Fatal(err)
		}
	})
	at := world.IdentityTransform()
	at.Position = mgl32.Vec3{0, 0, -30}
	box := a.spawn(t, 2, uuid.UUID{}, at, nil)
	a.meshInstance(t, box, gfx.MeshInstance{Mesh: uuid.UUID(meshG), Material: uuid.UUID(matG), Color: mgl32.Vec4{1, 1, 1, 1}})
	var full gfx.MeshID
	a.frameUntil(t, "the mesh", func(p *gfx.FramePacket) bool {
		if len(p.Instances) != 1 {
			return false
		}
		full = p.Instances[0].Mesh
		return full != 0
	})
	far, err := a.s.Add(box, gfx.SceneImpostorComponentID)
	if err != nil {
		t.Fatal(err)
	}
	far.(*gfx.SceneImpostor).Distance = 20
	a.frameUntil(t, "the picture", func(p *gfx.FramePacket) bool {
		return len(p.Instances) == 1 && p.Instances[0].Mesh != full && p.Instances[0].Entity == id(2)
	})
	a.s.Get(eye, world.TransformComponentID).(*world.Transform).Position[2] = -20
	a.s.Touch()
	a.frameUntil(t, "the mesh again", func(p *gfx.FramePacket) bool { return len(p.Instances) == 1 && p.Instances[0].Mesh == full })
}
