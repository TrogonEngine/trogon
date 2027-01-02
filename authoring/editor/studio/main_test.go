package studio

import (
	"image"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// Use the real edit and play worlds without requiring a display in CI.
type previewTypes struct{ core.BasePlugin }

func (previewTypes) ID() string                  { return "preview.types" }
func (previewTypes) Requires() []core.Capability { return []core.Capability{world.Capability} }
func (previewTypes) Build(a *core.App) error {
	if err := world.Register(a, world.Define[gfx.MeshInstance](gfx.DefaultMeshInstance()), world.Define[gfx.Camera](gfx.DefaultCamera()), world.Define[gfx.Sun](gfx.DefaultSun()), world.Define[gfx.SceneImpostor](gfx.DefaultSceneImpostor())); err != nil {
		return err
	}
	return map2d.Plugin{}.Build(a) // Studio's map components
}

func TestStandaloneEditor(t *testing.T) {
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	a := core.NewApp(store.NewPlugin(), previewTypes{})
	must(a.Start())
	defer func() { must(a.Shutdown()) }()
	s := &studio{root: t.TempDir(), path: "marker.scene"}
	for _, suffix := range []string{"", ".meta"} {
		data, err := os.ReadFile(filepath.Join("../examples/minimal/scenes", s.path+suffix))
		must(err)
		must(os.WriteFile(filepath.Join(s.root, s.path+suffix), data, 0600))
	}
	must(s.Init(a))
	size := logical(1920, 1200, 1.5)
	s.paint(size)
	if size != image.Pt(1280, 800) || s.layer.RGBAAt(s.viewRect(size).Min.X+10, topH+10).A != 0 {
		t.Fatal("viewport must remain transparent")
	}
	marker := s.current().id
	s.execute(platform.KeyRight, false)
	if s.current().local[0] != 1.25 || !s.scene.Document.Dirty() {
		t.Fatal(s.current(), s.status)
	}
	s.execute(platform.KeyZ, true)
	if s.current().local[0] != 1 {
		t.Fatal("undo", s.current())
	}
	s.execute(platform.KeyY, true)
	s.execute(platform.KeyN, true)
	if len(s.nodes) != 2 || s.current().id == marker || len(s.view.cubes) != 2 {
		t.Fatal("add", s.nodes, s.status)
	}
	s.paint(size)
	for _, b := range s.badges(size) {
		if s.nodes[b.index].id == marker {
			s.hit(b.at, size, false)
		}
	}
	if s.current().id != marker {
		t.Fatal("viewport selection")
	}
	s.execute(keyPlay, false)
	if s.play == nil || s.current().local[0] != 1.25 {
		t.Fatal("clone", s.status)
	}
	must((core.ManualDriver{}).Step(a))
	s.execute(platform.KeyRight, false)
	if s.current().local[0] != 1.5 {
		t.Fatal("play movement")
	}
	s.execute(platform.KeyS, true)
	if !s.scene.Document.Dirty() {
		t.Fatal("saved while playing")
	}
	s.execute(platform.KeyEscape, false)
	if s.play != nil || s.current().local[0] != 1.25 {
		t.Fatal("stop", s.status)
	}
	s.execute(platform.KeyS, true)
	must(s.scene.Document.Close())
	scene, err := project.Open(a, s.root, s.path, document.Recovery{})
	must(err)
	defer func() { must(scene.Document.Close()) }()
	s.scene = scene
	s.refresh(marker)
	if scene.Document.Dirty() || len(s.nodes) != 2 || s.current().local[0] != 1.25 {
		t.Fatal("save and reopen", s.nodes)
	}
}

func TestNearestBox(t *testing.T) {
	v := viewport{distance: 7, yaw: .2}
	near := node{pose: world.GlobalTransform{Position: v.rotation().Rotate(vec{0, 0, 2}), Rotation: mgl32.QuatIdent(), Scale: vec{1, 1, 1}}}
	far := near
	far.pose.Position = vec{}
	r := image.Rect(0, 0, 500, 500)
	if v.pick([]node{far, near}, r, image.Pt(250, 250)) != 1 {
		t.Fatal("did not select nearest marker")
	}
	if v.pick([]node{far, near}, r, image.Pt(2, 2)) != -1 {
		t.Fatal("background selected a marker")
	}
}

func TestUpdateNotice(t *testing.T) {
	ready := make(chan string, 1)
	s := studio{updateReady: ready, painted: image.Pt(960, 600), status: "Unsaved edit"}
	s.pollUpdate()
	if s.painted.X != 960 || s.updateReady == nil {
		t.Fatal("redrew before the update arrived")
	}
	ready <- "v0.1.0-alpha.10"
	s.pollUpdate()
	if s.updateVersion != "v0.1.0-alpha.10" || s.updateReady != nil || s.painted != (image.Point{}) || s.status != "Unsaved edit" {
		t.Fatal("update must only invalidate the overlay and leave the edit alone")
	}
}

// viewportRect returns the default workspace bounds for scene interaction tests.
func viewportRect(size image.Point) image.Rectangle {
	return new(studio).viewRect(size)
}
