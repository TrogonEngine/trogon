package characters

import (
	"bytes"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
)

func importRig() Rig {
	return Rig{ID: "human", Slots: []Slot{
		{ID: "body"}, {ID: "face"}, {ID: "teeth", Attach: "head"}, {ID: "hair", Optional: true, Attach: "head"},
	}}
}

// humanDoc builds a small skinned character: joints hips and head, a skinned
// body, a skinned face with morph targets and unskinned teeth under the head.
func humanDoc(headY float32) *gltf.Document {
	doc := gltf.NewDocument()
	tri := [][3]float32{{0, 0, 0}, {1, 0, 0}, {0, 1, 0}}
	mesh := func(name string, morphs ...string) *int {
		prim := &gltf.Primitive{Attributes: gltf.PrimitiveAttributes{gltf.POSITION: modeler.WritePosition(doc, tri)}}
		for range morphs {
			prim.Targets = append(prim.Targets, gltf.PrimitiveAttributes{gltf.POSITION: modeler.WritePosition(doc, tri)})
		}
		m := &gltf.Mesh{Name: name, Primitives: []*gltf.Primitive{prim}}
		if len(morphs) > 0 {
			names := make([]any, len(morphs))
			for i, s := range morphs {
				names[i] = s
			}
			m.Extras = map[string]any{"targetNames": names}
		}
		doc.Meshes = append(doc.Meshes, m)
		return gltf.Index(len(doc.Meshes) - 1)
	}
	ibm := modeler.WriteInverseBindMatrices(doc, [][4][4]float32{
		{{1, 0, 0, 0}, {0, 1, 0, 0}, {0, 0, 1, 0}, {0, -1, 0, 1}},
		{{1, 0, 0, 0}, {0, 1, 0, 0}, {0, 0, 1, 0}, {0, -headY, 0, 1}},
	})
	doc.Skins = []*gltf.Skin{{Name: "Armature", Joints: []int{1, 2}, InverseBindMatrices: gltf.Index(ibm)}}
	slot := func(s string) map[string]any { return map[string]any{"slot": s} }
	doc.Nodes = []*gltf.Node{
		{Name: "Armature", Children: []int{1, 3, 4}},
		{Name: "hips", Children: []int{2}},
		{Name: "head", Children: []int{5}},
		{Name: "Body", Mesh: mesh("Body"), Skin: gltf.Index(0), Extras: slot("body")},
		{Name: "Face", Mesh: mesh("Face", "jawOpen", "blink_L", "smile"), Skin: gltf.Index(0), Extras: slot("face")},
		{Name: "Teeth", Mesh: mesh("Teeth", "jawOpen"), Extras: slot("teeth")},
	}
	doc.Scenes[0].Nodes = []int{0}
	return doc
}

func encodeGLB(t *testing.T, doc *gltf.Document) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := gltf.NewEncoder(&buf).Encode(doc); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func importHuman(t *testing.T, doc *gltf.Document, rig Rig, previous []Part) Import {
	t.Helper()
	got, err := ImportGLTF(encodeGLB(t, doc), ImportOptions{Rig: rig, Source: "neutral.glb", Rights: "CC0", Previous: previous})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestImportGLTF(t *testing.T) {
	first := importHuman(t, humanDoc(1.6), importRig(), nil)
	if !strings.HasPrefix(first.Rig.BindPose, "gltf-bind:") {
		t.Fatalf("bind pose = %q", first.Rig.BindPose)
	}
	want := []Part{
		{"neutral.glb#Body", "body", "human", first.Rig.BindPose, "neutral.glb", "CC0", nil},
		{"neutral.glb#Face", "face", "human", first.Rig.BindPose, "neutral.glb", "CC0", []string{"jawOpen", "blink_L", "smile"}},
		{"neutral.glb#Teeth", "teeth", "human", first.Rig.BindPose, "neutral.glb", "CC0", []string{"jawOpen"}},
	}
	if !reflect.DeepEqual(first.Parts, want) {
		t.Fatalf("parts = %+v", first.Parts)
	}

	// Imported parts assemble, and teeth and face share the jawOpen control.
	c, err := Assemble(first.Rig, first.Parts, Preset{ID: "neutral", Parts: []string{"neutral.glb#Body", "neutral.glb#Face", "neutral.glb#Teeth"}, Weights: map[string]float64{"jawOpen": 0.5}})
	if err != nil {
		t.Fatal(err)
	}
	if got := c.controls; !slices.Equal(got, []string{"blink_L", "jawOpen", "smile"}) {
		t.Fatal(got)
	}

	// Reimport against the established rig keeps IDs and morph names, and
	// may add new morphs and parts.
	doc := humanDoc(1.6)
	doc.Meshes[1].Primitives[0].Targets = append(doc.Meshes[1].Primitives[0].Targets, doc.Meshes[1].Primitives[0].Targets[0])
	doc.Meshes[1].Extras.(map[string]any)["targetNames"] = []any{"jawOpen", "blink_L", "smile", "blink_R"}
	doc.Nodes = append(doc.Nodes, &gltf.Node{Name: "Hair", Mesh: gltf.Index(0), Skin: gltf.Index(0), Extras: map[string]any{"slot": "hair"}})
	doc.Nodes[0].Children = append(doc.Nodes[0].Children, 6)
	again := importHuman(t, doc, first.Rig, first.Parts)
	if again.Rig.BindPose != first.Rig.BindPose || len(again.Parts) != 4 || again.Parts[3].ID != "neutral.glb#Hair" {
		t.Fatalf("reimport = %+v", again)
	}
	if got := again.Parts[1].Morphs; !slices.Equal(got, []string{"jawOpen", "blink_L", "smile", "blink_R"}) {
		t.Fatal(got)
	}
	// Tiny float noise below the quantum keeps the bind pose.
	if got := importHuman(t, humanDoc(1.6+1e-6), first.Rig, first.Parts); got.Rig.BindPose != first.Rig.BindPose {
		t.Fatal(got.Rig.BindPose)
	}
}

func TestImportGLTFRejects(t *testing.T) {
	first := importHuman(t, humanDoc(1.6), importRig(), nil)
	for _, tc := range []struct {
		name, want string
		mutate     func(*gltf.Document, *ImportOptions)
	}{
		{"incompatible bind pose", "incompatible with rig", func(d *gltf.Document, o *ImportOptions) {
			*d = *humanDoc(1.8)
		}},
		{"skins disagree", "disagree on the bind pose of joint \"head\"", func(d *gltf.Document, _ *ImportOptions) {
			ibm := modeler.WriteInverseBindMatrices(d, [][4][4]float32{{{1, 0, 0, 0}, {0, 1, 0, 0}, {0, 0, 1, 0}, {0, -1.8, 0, 1}}})
			d.Skins = append(d.Skins, &gltf.Skin{Joints: []int{2}, InverseBindMatrices: gltf.Index(ibm)})
			d.Nodes[3].Skin = gltf.Index(1)
		}},
		{"no skin", "no skin", func(d *gltf.Document, _ *ImportOptions) {
			d.Skins = nil
			d.Nodes[3].Skin, d.Nodes[4].Skin = nil, nil
		}},
		{"teeth not under head", "missing required attachment to joint \"head\"", func(d *gltf.Document, _ *ImportOptions) {
			d.Nodes[2].Children = nil
			d.Nodes[0].Children = append(d.Nodes[0].Children, 5)
		}},
		{"skinned hair without head", "missing required attachment to joint \"head\"", func(d *gltf.Document, _ *ImportOptions) {
			ibm := modeler.WriteInverseBindMatrices(d, [][4][4]float32{{{1, 0, 0, 0}, {0, 1, 0, 0}, {0, 0, 1, 0}, {0, -1, 0, 1}}})
			d.Skins = append(d.Skins, &gltf.Skin{Joints: []int{1}, InverseBindMatrices: gltf.Index(ibm)})
			d.Nodes[3].Extras = map[string]any{"slot": "hair"}
			d.Nodes[3].Skin = gltf.Index(1)
		}},
		{"attachment joint absent", "not in the skeleton", func(d *gltf.Document, o *ImportOptions) {
			o.Rig.Slots[2].Attach = "jaw"
		}},
		{"unskinned without attachment", "not skinned", func(d *gltf.Document, _ *ImportOptions) {
			d.Nodes[3].Skin = nil
		}},
		{"no slot", "no slot extra", func(d *gltf.Document, _ *ImportOptions) {
			d.Nodes[3].Extras = map[string]any{"slot": "cape"}
		}},
		{"unnamed node", "unique name", func(d *gltf.Document, _ *ImportOptions) {
			d.Nodes[4].Name = "Body"
		}},
		{"unnamed morphs", "3 morph targets but 0 target names", func(d *gltf.Document, _ *ImportOptions) {
			d.Meshes[1].Extras = nil
		}},
		{"duplicate morph", "duplicate morph name \"smile\"", func(d *gltf.Document, _ *ImportOptions) {
			d.Meshes[1].Extras = map[string]any{"targetNames": []any{"smile", "blink_L", "smile"}}
		}},
		{"dropped morph", "drops morph \"blink_L\"", func(d *gltf.Document, o *ImportOptions) {
			d.Meshes[1].Extras = map[string]any{"targetNames": []any{"jawOpen", "blinkLeft", "smile"}}
			o.Previous = first.Parts
		}},
		{"dropped part", "drops part \"neutral.glb#Teeth\"", func(d *gltf.Document, o *ImportOptions) {
			d.Nodes[5].Name = "LowerTeeth"
			o.Previous = first.Parts
		}},
		{"moved part", "moves part", func(d *gltf.Document, o *ImportOptions) {
			o.Rig.Slots = append(o.Rig.Slots, Slot{ID: "skin"})
			d.Nodes[3].Extras = map[string]any{"slot": "skin"}
			o.Previous = first.Parts
		}},
		{"external buffer", "decode glTF", func(d *gltf.Document, _ *ImportOptions) {
			d.Buffers[0].URI = "outside.bin"
		}},
		{"rights", "rights", func(_ *gltf.Document, o *ImportOptions) { o.Rights = "" }},
		{"bad slot", "invalid or duplicate slot", func(_ *gltf.Document, o *ImportOptions) {
			o.Rig.Slots = append(o.Rig.Slots, Slot{ID: "face"})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := humanDoc(1.6)
			opts := ImportOptions{Rig: first.Rig, Source: "neutral.glb", Rights: "CC0"}
			opts.Rig.Slots = slices.Clone(opts.Rig.Slots)
			tc.mutate(doc, &opts)
			var data []byte
			if doc.Buffers[0].URI != "" {
				data = []byte(`{"asset":{"version":"2.0"},"buffers":[{"uri":"outside.bin","byteLength":4}]}`)
			} else {
				data = encodeGLB(t, doc)
			}
			_, err := ImportGLTF(data, opts)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}
