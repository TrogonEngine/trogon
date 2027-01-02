package studio

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"math"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/qmuntal/gltf"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func TestMeshCamera(t *testing.T) {
	a := openCharacterForTest(t, "mesh.character")
	s, c := a.s, &a.s.char
	m := &c.mesh
	preset := c.ed.Preset().Clone()
	pixels := func() [32]byte {
		t.Helper()
		if err := m.problem(); err != nil {
			t.Fatal(err)
		}
		return sha256.Sum256(m.img.Pix)
	}
	front := pixels()
	a.key(platform.KeyO, false, 1)
	if !c.showCamera || front != pixels() || m.version != 1 {
		t.Fatal("panel changed framing")
	}
	for _, b := range s.buttons {
		if strings.HasPrefix(b.field, "camera/") {
			if !b.bounds.In(image.Rectangle{Max: a.size}) || b.name == "" {
				t.Fatal("inaccessible camera control", b)
			}
			t.Log(b.field, b.step, b.bounds)
		}
	}
	a.nudge("camera/Profile", 0, 1)
	profile := pixels()
	a.nudge("camera/Back", 0, 1)
	back := pixels()
	if front == profile || profile == back || back == front {
		t.Fatal("view not rotated")
	}
	// The camera must actually change the depth axis, including for rig markers.
	a.key(platform.KeyQ, false, 6)
	if pixels() != profile {
		t.Fatal("keyboard and pointer disagree")
	}
	pr := m.projection(300, 400)
	if p := pr.project(m.target.Add(vec{1, 0, 0})); math.Abs(float64(p[0])) > 1e-4 || p[2] < 1 {
		t.Fatal("wrong profile", p)
	}
	a.key(platform.KeyW, false, 1)
	a.key(platform.KeyEqual, false, 4)
	if pixels() == profile || m.camera.pitch != 10 || m.camera.factor() != .5 {
		t.Fatal("pitch or distance", m.camera)
	}
	a.nudge("camera/pitch", -1, 1)
	a.nudge("camera/distance", 1, 4)
	if pixels() != profile {
		t.Fatal("could not undo camera changes")
	}
	a.key(platform.KeyDown, false, 1)
	a.nudge("camera/part", 0, 1)
	if m.camera.slot != "head" || m.target == m.center {
		t.Fatal("missing part pivot")
	}
	var lo, hi = float32(1e6), float32(-1e6)
	for _, part := range m.sources[0].parts {
		if part.slot == "head" {
			for _, v := range part.posed {
				lo, hi = min(lo, v[1]), max(hi, v[1])
			}
		}
	}
	if math.Abs(float64(lo+hi)-float64(m.img.Rect.Dy())) > .001 {
		t.Fatal("part not centered", lo, hi)
	}
	for range len(c.ed.Assembly().Joints) {
		if c.cameraJoint == "head" {
			break
		}
		a.nudge("camera/joint", 1, 1)
	}
	a.nudge("camera/focus", 0, 1)
	if m.camera.joint != "head" || m.camera.slot != "" || m.target != m.sources[0].nodes[1].world.Col(3).Vec3() {
		t.Fatal("wrong joint", m.camera, m.target)
	}
	a.key(platform.KeyR, false, 1)
	view := s.viewRect(a.size)
	marker := false
	for _, b := range s.buttons {
		if b.field == "rig/marker/head" && view.Min.Add(view.Size().Div(2)).In(b.bounds) {
			marker = true
		}
	}
	if !marker {
		t.Fatal("joint target not aligned")
	}
	a.key(platform.KeyEscape, false, 1)
	a.key(keyPlay, false, 1)
	a.key(platform.KeySpace, false, 1)
	before := pixels()
	a.key(platform.KeyE, false, 1)
	if c.aud == nil || !c.aud.Paused() || before == pixels() {
		t.Fatal("orbit while paused")
	}
	a.key(keyPlay, false, 1)
	a.key(platform.Key0, false, 1)
	if front != pixels() || m.camera != (meshCamera{}) || c.slotID() != "head" || c.ed.Records() != 0 || c.ed.Dirty() || !reflect.DeepEqual(c.ed.Preset(), preset) {
		t.Fatalf("reset or character changed %x %x %s %v %d", front, pixels(), c.slotID(), m.camera, c.ed.Records())
	}
	t.Logf("front and reset %x, profile %x, back %x", front, profile, back)
}

func TestMeshCameraFallback(t *testing.T) {
	a := openCharacterForTest(t, "guide.character")
	s, c := a.s, &a.s.char
	var snapshot AccessibilitySnapshot
	s.access.publish = func(v AccessibilitySnapshot) { snapshot = v }
	a.key(platform.KeyDown, false, 1)
	s.publishAccess(a.size)
	t.Log(snapshot.Status)
	if c.slotID() != "head" || !strings.Contains(snapshot.Status, "Schematic preview") || !strings.Contains(snapshot.Status, ".gltf") || !strings.Contains(snapshot.Status, "joint weights") {
		t.Fatal("missing source or reason", snapshot.Status)
	}
	a = openCharacterForTest(t, "mesh.character")
	s, c = a.s, &a.s.char
	a.key(platform.KeyDown, false, 1)
	a.key(platform.KeyO, false, 1)
	m := &c.mesh
	original := sha256.Sum256(m.img.Pix)
	// Force a failure in the actual selected mesh, then turn away from it.
	part := &m.sources[0].parts[0]
	old := part.indices
	part.blend = true
	part.alpha = .5
	part.indices = nil
	for range maxBlendLayers + 1 {
		part.indices = append(part.indices, old...)
	}
	a.key(platform.KeyE, false, 1)
	t.Log(m.problem())
	if err := fmt.Sprint(m.problem()); !strings.Contains(err, part.source) || !strings.Contains(err, "layers per pixel 33 / 32") || c.slotID() != "head" {
		t.Fatal(err, c.slotID())
	}
	s.paint(a.size)
	if m.problem() == nil || !c.showCamera {
		t.Fatal("lost cached diagnostic or camera")
	}
	part.indices = old
	part.blend = false
	a.key(platform.Key0, false, 1)
	if m.problem() != nil || sha256.Sum256(m.img.Pix) != original || c.slotID() != "head" || c.ed.Dirty() {
		t.Fatal("recovery", m.problem())
	}
	// An asset change must identify the file before decoding.
	if err := os.WriteFile(s.root+"/mesh/guide.gltf", []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	m.assembly = nil
	s.paint(a.size)
	if fmt.Sprint(m.problem()) != "mesh/guide.gltf changed" || c.slotID() != "head" {
		t.Fatal(m.problem())
	}
}

// Reproduce the oversized export used by the Vulkan window check.
func TestMeshSourceLimit(t *testing.T) {
	a := openCharacterForTest(t, "mesh.character")
	s, c := a.s, &a.s.char
	a.key(platform.KeyDown, false, 1)
	path := s.root + "/mesh/guide.gltf"
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc gltf.Document
	if err = json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	body := doc.Meshes[0]
	body.Primitives = slices.Repeat(body.Primitives[:1], 834)
	raw, err = json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	// Reopen from disk so Studio reads the new digest and decodes the real file.
	app := core.NewApp(store.NewPlugin(), previewTypes{})
	if err = app.Start(); err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	reopened := &studio{root: s.root, path: s.path, charPath: s.charPath}
	if err = reopened.Init(app); err != nil {
		t.Fatal(err)
	}
	c = &reopened.char
	reopened.execute(keyCharacter, false)
	reopened.execute(platform.KeyDown, false)
	var snapshot AccessibilitySnapshot
	reopened.access.publish = func(v AccessibilitySnapshot) { snapshot = v }
	reopened.paint(a.size)
	t.Log(snapshot.Status)
	if !strings.Contains(snapshot.Status, "mesh/guide.gltf: Chassis: triangles 500400 / 500000") || c.slotID() != "head" || c.ed.Dirty() {
		t.Fatal("wrong budget or selection", snapshot.Status, c.ed.Problem())
	}
}

func TestCharacterPortraitAndFacePresets(t *testing.T) {
	a := openCharacterForTest(t, "mesh.character")
	c := &a.s.char
	m := &c.mesh
	initial := sha256.Sum256(m.img.Pix)
	a.key(platform.KeyO, false, 1)
	a.key(platform.KeyP, false, 1)
	if !m.camera.portrait || m.target == m.center || sha256.Sum256(m.img.Pix) == initial || c.ed.Dirty() {
		t.Fatal("portrait framing failed", m.camera, m.target, m.center)
	}
	size := m.img.Rect.Size()
	scale := m.projection(float32(size.X), float32(size.Y)).scale
	lo, hi := float32(1e9), float32(-1e9)
	for _, src := range m.sources {
		for _, p := range src.parts {
			if p.slot == "head" || p.slot == "face" {
				for _, v := range p.posed {
					lo, hi = min(lo, v[1]), max(hi, v[1])
				}
			}
		}
	}
	if lo < 0 || hi > float32(size.Y) || math.Abs(float64(lo+hi)-float64(size.Y)) > .01 {
		t.Fatal("head not centered", lo, hi, size)
	}
	a.key(keyPlay, false, 1)
	a.key(platform.Key1, true, 1)
	if c.ed.Dirty() || !m.camera.portrait || scale != m.projection(float32(size.X), float32(size.Y)).scale {
		t.Fatal("audition changed portrait or preset")
	}
	a.key(keyPlay, false, 1)
	a.key(platform.Key0, false, 1)
	if initial != sha256.Sum256(m.img.Pix) {
		t.Fatal("reset did not restore framing")
	}
	a.key(platform.KeyO, false, 1)
	a.key(platform.Key1, true, 1)
	if c.ed.Preset().Faces[1]["smile"] != .2 {
		t.Fatal("missing stored face")
	}
	a.nudge("morph/smile", 1, 1)
	a.key(platform.Key1, false, 1)
	if c.ed.Preset().Weights["smile"] != .2 {
		t.Fatal("face was not recalled")
	}
	a.key(platform.KeyZ, true, 1)
	if c.ed.Preset().Weights["smile"] != .25 {
		t.Fatal("face was not undone")
	}
}
