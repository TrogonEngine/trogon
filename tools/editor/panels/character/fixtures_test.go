package character

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
	"github.com/trogonengine/trogon/actors/characters"
)

var update = flag.Bool("update", false, "rewrite testdata from the fixture builders")

// mesh is one mesh node of a part source. skin 0 binds hips and head,
// skin 1 only hips and -1 none; under "head" nests it under that joint.
type mesh struct {
	name, slot string
	morphs     []string
	skin       int
	under      string
}

// partSource builds a self-contained glTF part file on a two-joint
// skeleton whose head joint is at headY.
func partSource(headY float32, meshes ...mesh) []byte {
	doc := gltf.NewDocument()
	doc.Asset.Copyright = "CC0-1.0 (Trogon test fixture)"
	tri := [][3]float32{{0, 0, 0}, {0.1, 0, 0}, {0, 0.1, 0}}
	doc.Nodes = []*gltf.Node{{Name: "Armature", Children: []int{1}}, {Name: "hips", Children: []int{2}}, {Name: "head"}}
	hips := [4][4]float32{{1, 0, 0, 0}, {0, 1, 0, 0}, {0, 0, 1, 0}, {0, -1, 0, 1}}
	head := [4][4]float32{{1, 0, 0, 0}, {0, 1, 0, 0}, {0, 0, 1, 0}, {0, -headY, 0, 1}}
	doc.Skins = []*gltf.Skin{
		{Name: "Armature", Joints: []int{1, 2}, InverseBindMatrices: gltf.Index(modeler.WriteInverseBindMatrices(doc, [][4][4]float32{hips, head}))},
		{Name: "Hips", Joints: []int{1}, InverseBindMatrices: gltf.Index(modeler.WriteInverseBindMatrices(doc, [][4][4]float32{hips}))},
	}
	for _, m := range meshes {
		prim := &gltf.Primitive{Attributes: gltf.PrimitiveAttributes{gltf.POSITION: modeler.WritePosition(doc, tri)}}
		names := make([]any, len(m.morphs))
		for i, s := range m.morphs {
			names[i] = s
			prim.Targets = append(prim.Targets, gltf.PrimitiveAttributes{gltf.POSITION: modeler.WritePosition(doc, tri)})
		}
		gm := &gltf.Mesh{Name: m.name, Primitives: []*gltf.Primitive{prim}}
		if len(names) > 0 {
			gm.Extras = map[string]any{"targetNames": names}
		}
		doc.Meshes = append(doc.Meshes, gm)
		n := &gltf.Node{Name: m.name, Mesh: gltf.Index(len(doc.Meshes) - 1), Extras: map[string]any{"slot": m.slot}}
		if m.skin >= 0 {
			n.Skin = gltf.Index(m.skin)
		}
		doc.Nodes = append(doc.Nodes, n)
		parent := 0
		if m.under == "head" {
			parent = 2
		}
		doc.Nodes[parent].Children = append(doc.Nodes[parent].Children, len(doc.Nodes)-1)
	}
	var buf bytes.Buffer
	enc := gltf.NewEncoder(&buf)
	enc.AsBinary = false
	if err := enc.Encode(doc); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

// fixtureSources are the part library of testdata.
func fixtureSources() map[string][]byte {
	const y = 1.6
	face := []string{"blink", "brow_up", "smile", "viseme.aa", "viseme.mm", "viseme.oh"}
	return map[string][]byte{
		"parts/body.gltf":     partSource(y, mesh{name: "Body", slot: "body"}),
		"parts/head.gltf":     partSource(y, mesh{name: "Head", slot: "head", morphs: face}),
		"parts/hair_a.gltf":   partSource(y, mesh{name: "HairA", slot: "hair", morphs: []string{"hair_volume"}}),
		"parts/hair_b.gltf":   partSource(y, mesh{name: "HairB", slot: "hair"}),
		"parts/clothing.gltf": partSource(y, mesh{name: "Shirt", slot: "clothing"}, mesh{name: "Jacket", slot: "clothing"}),
		"parts/glasses.gltf":  partSource(y, mesh{name: "Glasses", slot: "glasses", skin: -1, under: "head"}),
		// Another skeleton: the head joint is 15 cm higher.
		"parts/hair_tall.gltf": partSource(1.75, mesh{name: "HairTall", slot: "hair"}),
		// Skinned to the hips only, so not attached to the head.
		"parts/hair_loose.gltf": partSource(y, mesh{name: "HairLoose", slot: "hair", skin: 1}),
	}
}

// fixturePreset is testdata/guide.character, with the bind pose the
// body source gives.
func fixturePreset(bindPose string) *Preset {
	const ms = time.Millisecond
	return &Preset{
		SchemaVersion: 1,
		ID:            "guide",
		Rig: characters.Rig{ID: "human", BindPose: bindPose, Slots: []characters.Slot{
			{ID: "body"},
			{ID: "head", Attach: "head"},
			{ID: "hair", Optional: true, Attach: "head"},
			{ID: "clothing", Optional: true},
			{ID: "glasses", Optional: true, Attach: "head"},
		}},
		Library: "parts",
		Parts:   []string{"parts/body.gltf#Body", "parts/head.gltf#Head", "parts/hair_a.gltf#HairA", "parts/clothing.gltf#Shirt"},
		Weights: map[string]float64{"smile": 0.2, "hair_volume": 0.5},
		Lines: []Line{{
			ID: "greet", Text: "Hello there, welcome aboard.", Audio: "audio/greet.ogg", FPS: 30, Length: 1500 * ms,
			Script: characters.Script{
				Expression: []characters.Track{
					{Morph: "brow_up", Keys: []characters.Key{{At: 0, Value: 0}, {At: 400 * ms, Value: 0.6}, {At: 1200 * ms, Value: 0.1}}},
					{Morph: "smile", Keys: []characters.Key{{At: 0, Value: 0.2}, {At: 1000 * ms, Value: 0.7}}},
				},
				Speech: characters.Speech{Blend: 40 * ms, Mouth: []string{"smile"}, Cues: []characters.Cue{
					{At: 100 * ms, Viseme: "viseme.aa", Weight: 1},
					{At: 250 * ms, Viseme: "viseme.mm", Weight: 0.9},
					{At: 380 * ms, Viseme: "viseme.oh", Weight: 0.8},
					{At: 520 * ms},
					{At: 700 * ms, Viseme: "viseme.aa", Weight: 0.7},
					{At: 860 * ms, Viseme: "viseme.oh", Weight: 1},
					{At: 1000 * ms, Viseme: "viseme.mm", Weight: 0.6},
					{At: 1150 * ms},
				}},
				Blink: characters.Blink{Morph: "blink", Starts: []time.Duration{300 * ms, 1100 * ms}, Close: 60 * ms, Open: 100 * ms},
				Gaze: characters.Gaze{
					Eyes:  characters.Angles{Yaw: 0.5, Pitch: 0.35},
					Head:  characters.Angles{Yaw: 1, Pitch: 0.5},
					Looks: []characters.Look{{At: 0, Target: [3]float64{0, 0, 1}}, {At: 600 * ms, Target: [3]float64{1.5, 0.2, 1}}, {At: 1300 * ms, Target: [3]float64{-0.4, 0, 1}}},
				},
			},
			Body: []JointTrack{
				{Joint: "head", Keys: []JointKey{{At: 0}, {At: 500 * ms, Yaw: 0.1, Pitch: -0.05}, {At: 1200 * ms, Yaw: -0.05, Pitch: 0.05}}},
				{Joint: "hips", Keys: []JointKey{{At: 0}, {At: 1500 * ms, Yaw: 0.05, Roll: 0.02}}},
			},
		}, {
			ID: "farewell", Text: "Safe travels.", FPS: 24, Length: 900 * ms,
			Script: characters.Script{
				Speech: characters.Speech{Blend: 30 * ms, Cues: []characters.Cue{
					{At: 80 * ms, Viseme: "viseme.aa", Weight: 0.8},
					{At: 300 * ms, Viseme: "viseme.oh", Weight: 0.9},
					{At: 560 * ms},
				}},
				Gaze: characters.Gaze{Eyes: characters.Angles{Yaw: 0.5, Pitch: 0.35}, Head: characters.Angles{Yaw: 1, Pitch: 0.5},
					Looks: []characters.Look{{At: 0, Target: [3]float64{0, 0, 1}}, {At: 600 * ms, Target: [3]float64{-0.8, 0.1, 1}}}},
			},
			Body: []JointTrack{{Joint: "head", Keys: []JointKey{{At: 0}, {At: 450 * ms, Pitch: 0.15}, {At: 900 * ms}}}},
		}},
	}
}

// fixtures returns every generated testdata file.
func fixtures(t *testing.T) map[string][]byte {
	t.Helper()
	files := fixtureSources()
	imp, err := characters.ImportGLTF(files["parts/body.gltf"], characters.ImportOptions{
		Rig: characters.Rig{ID: "human", Slots: []characters.Slot{{ID: "body"}}}, Source: "parts/body.gltf", Rights: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	data, err := fixturePreset(imp.Rig.BindPose).Marshal()
	if err != nil {
		t.Fatal(err)
	}
	files["guide.character"] = data
	return files
}

// TestFixtures keeps testdata equal to its builders. Run with -update to
// rewrite it.
func TestFixtures(t *testing.T) {
	for name, want := range fixtures(t) {
		path := filepath.Join("testdata", filepath.FromSlash(name))
		if *update {
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, want, 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		got, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s differs from its builder (%v): run go test ./character -run TestFixtures -update", path, err)
		}
	}
}
