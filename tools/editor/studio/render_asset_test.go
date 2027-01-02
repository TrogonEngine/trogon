package studio

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/graphics/render/pipeline/meshshader"
)

func TestSaveRenderAsset(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	const name = ".author/previews/scene.png"
	write := func(w io.Writer) error {
		_, err := io.WriteString(w, "original")
		return err
	}
	fail := func(w io.Writer) error {
		_, _ = io.WriteString(w, "partial")
		return io.ErrShortWrite
	}
	if err := saveRenderAsset(root, name, fail); !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("encoding error lost: %v", err)
	}
	if _, err := root.Stat(name); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("partial file left behind: %v", err)
	}
	if err := saveRenderAsset(root, name, write); err != nil {
		t.Fatal(err)
	}
	if err := saveRenderAsset(root, name, fail); !errors.Is(err, os.ErrExist) {
		t.Fatalf("expected an exclusive create error: %v", err)
	}
	if got, err := root.ReadFile(name); err != nil || string(got) != "original" {
		t.Fatalf("existing asset changed: %q %v", got, err)
	}
}

func TestMeshPreviewView(t *testing.T) {
	points := []mgl32.Vec3{{101, -10, 22}, {102, -8, 25}, {104, -12, 20}}
	m := gfx.MeshData{Indices: []uint32{0, 1, 2}}
	for _, p := range points {
		m.Vertices = append(m.Vertices, p[0], p[1], p[2], 0, 0, 1)
	}
	view := meshPreviewView(&m, mgl32.Vec4{})
	var span float32
	for _, p := range points {
		c := view.Transform.Mul4x1(p.Vec4(1))
		if !(c[0] >= -.901 && c[0] <= .901 && c[1] >= -.901 && c[1] <= .901 && c[2] > 0 && c[2] < 1 && c[3] == 1) {
			t.Fatalf("off-centre mesh is clipped: %v", c)
		}
		span = max(span, c[0], c[1])
	}
	if span < .899 {
		t.Fatalf("mesh does not fill preview: %v", span)
	}
}

type previewQuads struct{ cubes }

func (previewQuads) Mesh(assets.Handle) (*assets.Mesh, bool) {
	var vertices bytes.Buffer
	for _, xy := range [][2]float32{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}} {
		_ = binary.Write(&vertices, binary.LittleEndian, [6]float32{xy[0], xy[1], 0, 0, 0, 1})
	}
	return &assets.Mesh{
		Layout: assets.AttrPosition | assets.AttrNormal, VertexCount: 4, Vertices: vertices.Bytes(),
		IndexFormat: assets.Index16, Indices: []byte{0, 0, 1, 0, 2, 0, 0, 0, 2, 0, 3, 0},
		Submeshes: []assets.Submesh{{IndexCount: 3}, {FirstIndex: 3, IndexCount: 3}},
	}, true
}

func previewObjects(e *studio) {
	e.view.distance, e.view.pitch, e.view.yaw, e.view.focus = 4, .1, 0, vec{}
	e.view.meshes.loaded, e.view.meshes.reg = map[uuid.UUID]*meshState{}, previewQuads{}
	var a node
	a.id, a.mesh.Mesh, a.mesh.Color, a.mesh.Channels = worldtest.ID(1), worldtest.ID(4), mgl32.Vec4{.25, 0, 0, 1}, 2
	a.pose.Rotation, a.pose.Scale = mgl32.QuatIdent(), vec{1, 1, 1}
	b, hidden := a, a
	b.id, b.pose.Position, b.dynamic = worldtest.ID(2), vec{4, 0, 0}, true
	hidden.hidden, hidden.mesh.Mesh = true, worldtest.ID(5)
	hidden.mesh.Color, hidden.pose.Position = mgl32.Vec4{0, 1, 0, 1}, vec{0, 0, 1}
	var sun node
	sun.sun, sun.pose.Rotation = &gfx.Sun{Color: vec{1, 1, 1}, Channels: 2}, mgl32.QuatIdent()
	e.nodes = []node{a, b, hidden, sun}
}

func TestScenePreviewSnapshot(t *testing.T) {
	e := &studio{}
	previewObjects(e)
	for _, ortho := range []bool{false, true} {
		e.view.ortho = ortho
		data, p := e.scenePreview(image.Pt(4096, 2304))
		v := p.Views[0]
		if len(data) != 1 || len(p.Instances) != 4 || v.Width != 2048 || v.Height != 1152 {
			t.Fatal(len(data), len(p.Instances), v.Width, v.Height)
		}
		for i, in := range p.Instances {
			if in.Mesh != 1 || in.Submesh != uint32(i%2) || in.Channels != 2 || in.Transform[12] != float32(i/2*4) {
				t.Fatal("incorrect mesh instance", in)
			}
		}
		center := v.Proj.Mul4(v.View).Mul4x1(mgl32.Vec4{0, 0, 0, 1})
		if center[2] <= 0 || center[2] > center[3] || mgl32.Abs(center[1]/center[3]) > .001 || p.Sun.Channels != 2 {
			t.Fatal("incorrect preview camera or sun", center, p.Sun)
		}
	}
	_, static, _ := e.rigidObjects(true)
	if len(static) != 1 || static[0].Entity != worldtest.ID(1) {
		t.Fatal("unexpected lightmap objects", static)
	}
}

func TestScenePreviewPNG(t *testing.T) {
	if !meshshader.NativeBuild {
		t.Skip("requires native mesh shaders")
	}
	s := newAssetStudio(t)
	s.studio.size = s.size
	previewObjects(s.studio)
	size := s.viewRect(s.size).Size()
	s.exportScenePreview()
	clear(s.nodes)
	if s.assetPanel == nil {
		t.Fatal(s.status)
	}
	s.wait()
	if strings.Contains(s.assetPanel.note, "VK_EXT_mesh_shader") {
		t.Skip(s.assetPanel.note)
	}
	files, err := filepath.Glob(filepath.Join(s.root, ".author", "previews", "scene-*.png"))
	if err != nil || len(files) != 1 {
		t.Fatal(err, files, s.assetPanel.note)
	}
	content, err := os.ReadFile(files[0])
	s.must(err)
	img, err := png.Decode(bytes.NewReader(content))
	s.must(err)
	r, g, b, a := img.At(size.X/2, size.Y/2).RGBA()
	_, _, _, edge := img.At(0, 0).RGBA()
	if img.Bounds().Size() != size || r < 134*257 || r > 139*257 || g != 0 || b != 0 || a != 65535 || edge != 0 {
		t.Fatal("unexpected preview dimensions, sRGB colour or alpha", size, img.Bounds(), r, g, b, a, edge)
	}
}
