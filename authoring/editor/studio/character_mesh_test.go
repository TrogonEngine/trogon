package studio

import (
	"crypto/sha256"
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/panels/character"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func TestMeshCharacter(t *testing.T) {
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS("../panels/character/testdata")); err != nil {
		t.Fatal(err)
	}
	app := core.NewApp(store.NewPlugin(), previewTypes{})
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	s := &studio{root: root, path: "level.scene", charPath: "mesh.character"}
	if err := s.Init(app); err != nil {
		t.Fatal(err)
	}
	if err := s.char.ed.Problem(); err != nil {
		t.Fatal(err)
	}
	s.char.on = true
	m := &s.char.mesh
	paint := func() [32]byte {
		s.paint(image.Pt(1100, 780))
		if m.img == nil || len(m.sources) != 1 {
			t.Fatal("no shaded preview")
		}
		return sha256.Sum256(m.img.Pix)
	}
	rest := paint()
	// modeler supplies inverse binds in row order. The fixture's head
	// and hip translations both cancel out in bind pose.
	for _, joint := range m.sources[0].parts[0].skin {
		if !joint.matrix.ApproxEqual(mgl32.Ident4()) {
			t.Fatal("inverse bind", joint)
		}
	}
	if err := s.char.ed.SetWeight("blink", 1); err != nil {
		t.Fatal(err)
	}
	if paint() == rest {
		t.Fatal("blink had no effect")
	}
	if err := s.char.ed.Undo(); err != nil {
		t.Fatal(err)
	}
	if paint() != rest {
		t.Fatal("undo did not restore preview")
	}
	a, err := s.char.ed.Audition("greet")
	if err != nil {
		t.Fatal(err)
	}
	s.char.aud = a
	a.Seek(600 * time.Millisecond)
	turned := paint()
	if turned == rest {
		t.Fatal("no pose")
	}
	ver := m.version
	if paint() != turned || m.version != ver {
		t.Fatal("still pose uploaded twice")
	}
	a.Seek(0)
	if paint() == turned {
		t.Fatal("did not rewind")
	}
	a.Seek(600 * time.Millisecond)
	if paint() != turned {
		t.Fatal("seek produced a different image")
	}
	if err := os.WriteFile(filepath.Join(root, "mesh/guide.gltf"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readCharacterMesh(root, s.char.ed.Assembly()); err == nil {
		t.Fatal("changed source accepted")
	}
}

func TestMeshPose(t *testing.T) {
	// A morph moves x from 1 to 2. The left joint moves the point up
	// four units with 25 percent influence, then the parent moves both.
	part := meshPart{base: [][3]float32{{1, 0, 0}}, posed: make([]vec, 1), targets: []meshMorph{{"smile", [][3]float32{{2, 0, 0}}, nil}},
		joints: [][4]uint16{{0, 1}}, weights: [][4]float32{{.25, .75}},
		skin: []meshJoint{{node: 1, inverse: mgl32.Translate3D(0, -1, 0)}, {node: 0, inverse: mgl32.Ident4()}}}
	src := &meshSource{nodes: []meshNode{{parent: -1, bind: mgl32.Translate3D(3, 0, 0)}, {parent: 0, bind: mgl32.Translate3D(0, 5, 0)}}, order: []int{0, 1}, parts: []meshPart{part}}
	m := characterMesh{sources: []*meshSource{src}}
	if !m.pose(nil, map[string]float64{"smile": .5}, false) || part.posed[0] != (vec{5, 1, 0}) {
		t.Fatal(part.posed)
	}
	src.parts[0].skin = nil
	src.parts[0].node = 1
	if !m.pose(nil, nil, false) || part.posed[0] != (vec{4, 5, 0}) {
		t.Fatal("rigid attachment", part.posed)
	}
}

func TestMeshDepth(t *testing.T) {
	m := characterMesh{img: image.NewRGBA(image.Rect(0, 0, 20, 20)), depth: make([]float32, 400)}
	m.triangle(vec{0, 0, 2}, vec{20, 0, 2}, vec{0, 20, 2}, &meshPart{color: 0xff0000}, nil, defaultMeshLighting().light())
	m.triangle(vec{0, 0, 1}, vec{20, 0, 1}, vec{0, 20, 1}, &meshPart{color: 0xff}, nil, defaultMeshLighting().light())
	if c := m.img.RGBAAt(3, 3); c.R < 150 || c.B != 0 {
		t.Fatal(c)
	}
}

func TestMeshFallback(t *testing.T) {
	root := "../panels/character/testdata"
	raw, err := os.ReadFile(filepath.Join(root, "guide.character"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := character.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	asm, err := character.Assemble(os.DirFS(root), p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = readCharacterMesh(root, asm); err == nil {
		t.Fatal("unweighted triangle accepted")
	}
}
