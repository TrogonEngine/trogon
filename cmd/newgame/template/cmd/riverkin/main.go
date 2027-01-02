// Command riverkin bakes a tiny skinned mage from cloth profiles and
// weighted rings. Run it from the root of a generated game.
package main

import (
	"bytes"
	"fmt"
	"log"
	"math"
	"os"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/content/assets/pak"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

type vec = mgl32.Vec3
type weight = assets.Influence

func guid(n int) assets.GUID {
	return assets.MustParseGUID(fmt.Sprintf("0193a0bb-2222-7000-8000-%012x", n))
}

const (
	root = iota
	body
	head
	tip
	leftArm
	leftElbow
	rightArm
	rightElbow
	leftBoot
	rightBoot
)

// Translation-only bind pose. Keep this table in rig.joints order.
var joints = [...]struct {
	name   string
	parent int
	offset vec
}{
	{"root", -1, vec{}},
	{"body", root, vec{0, -.15, 0}},
	{"head", body, vec{0, .68, 0}},
	{"tip", head, vec{0, 1.03, -.08}},
	{"left_arm", body, vec{-.42, .44, 0}},
	{"left_elbow", leftArm, vec{-.17, -.29, .08}},
	{"right_arm", body, vec{.42, .44, 0}},
	{"right_elbow", rightArm, vec{.17, -.29, .08}},
	{"left_boot", root, vec{-.26, -.35, 0}},
	{"right_boot", root, vec{.26, -.35, 0}},
}

func rigid(i int) weight { return blend(i, root, 0) }
func blend(i, j int, t float32) weight {
	return weight{Joints: [4]uint16{uint16(i), uint16(j)}, Weights: [4]float32{1 - t, t}}
}

const (
	ink = iota
	indigo
	tide
	foam
	coral
	gold
	leather
	mitten
	light
)

var palette = [...]struct {
	name        string
	color, glow vec
}{
	{"Midnight", vec{.006, .007, .023}, vec{}},
	{"Indigo", vec{.045, .058, .245}, vec{.006, .01, .03}},
	{"Estuary", vec{.015, .28, .35}, vec{.001, .035, .044}},
	{"Surf", vec{.06, .76, .67}, vec{0, .055, .04}},
	{"Persimmon", vec{1, .095, .022}, vec{.07, .007, 0}},
	{"Marigold", vec{1, .52, .053}, vec{.12, .047, 0}},
	{"Chestnut", vec{.183, .059, .045}, vec{}},
	{"Peach", vec{1, .45, .19}, vec{.06, .03, .012}},
	{"Lantern", vec{1, .94, .55}, vec{1.1, .96, .48}},
}

// Each triangle has a flat normal, while rings on the same cloth seam
// share positions and bone weights even across a material change.
type vertex struct {
	p vec
	w weight
}
type sculpt [len(palette)][]vertex

type ring struct {
	c      vec
	rx, rz float32
	tilt   float32 // curl angle in degrees about the local depth axis
	w      weight
	mat    int // fabric from previous ring to this one
}

func (s *sculpt) sweep(n int, x, y, z vec, rings ...ring) {
	prev, next := make([]vertex, n), make([]vertex, n)
	for k, r := range rings {
		sin, cos := math.Sincos(float64(r.tilt) * math.Pi / 180)
		across := x.Mul(float32(cos)).Add(y.Mul(float32(sin)))
		for i := range n {
			a, b := math.Sincos(2 * math.Pi * float64(i) / float64(n))
			p := r.c.Add(across.Mul(r.rx * float32(b))).Sub(z.Mul(r.rz * float32(a)))
			next[i] = vertex{p, r.w}
		}
		if k > 0 {
			for i := range n {
				j := (i + 1) % n
				if rings[k-1].rx > 0 {
					s[r.mat] = append(s[r.mat], prev[i], prev[j], next[j])
				}
				if r.rx > 0 {
					s[r.mat] = append(s[r.mat], prev[i], next[j], next[i])
				}
			}
		}
		prev, next = next, prev
	}
}

var X, Y, Z = vec{1, 0, 0}, vec{0, 1, 0}, vec{0, 0, 1}

func (s *sculpt) cloth(n int, rings ...ring) { s.sweep(n, X, Y, Z, rings...) }

// oval is an ellipsoid whose Y axis can tilt toward the viewer.
func (s *sculpt) oval(mat int, w weight, c, radius vec, axis vec, n int) {
	const rows = 8
	var rowsOfCloth [rows + 1]ring
	for i := range rows + 1 {
		a, b := math.Sincos(math.Pi * (float64(i)/rows - .5))
		if i == 0 || i == rows {
			b = 0
		}
		rowsOfCloth[i] = ring{c.Add(axis.Mul(float32(a) * radius[1])), float32(b) * radius[0], float32(b) * radius[2], 0, w, mat}
	}
	s.sweep(n, X, axis, X.Cross(axis), rowsOfCloth[:]...)
}

func bake() ([]byte, error) {
	var shape sculpt
	shape.dress()
	shape.hood()
	data := gfx.MeshData{Label: "Riverkin"}
	var weights []weight
	var materials []assets.GUID
	var subs []assets.Submesh
	var entries []pak.Entry
	for index, surface := range shape {
		dye := palette[index]
		m := assets.DefaultMaterial()
		m.Name, m.BaseColor, m.Emissive = dye.name, dye.color.Vec4(1), dye.glow
		m.Metallic, m.Roughness = 0, .83
		if index == gold {
			m.Metallic, m.Roughness = .28, .42
		}
		id := guid(10 + index)
		entries = append(entries, pak.Entry{GUID: id, Data: assets.EncodeMaterial(id, &m)})
		materials = append(materials, id)
		sub := assets.Submesh{Material: uint32(index), FirstIndex: uint32(len(data.Indices)), IndexCount: uint32(len(surface))}
		sub.Bounds.Min, sub.Bounds.Max = surface[0].p, surface[0].p
		for len(surface) > 0 {
			a, b, c := surface[0].p, surface[1].p, surface[2].p
			normal := b.Sub(a).Cross(c.Sub(a)).Normalize()
			for _, v := range surface[:3] {
				for k, f := range v.p {
					sub.Bounds.Min[k] = min(sub.Bounds.Min[k], f)
					sub.Bounds.Max[k] = max(sub.Bounds.Max[k], f)
				}
				data.Vertices = append(data.Vertices, v.p[:]...)
				data.Vertices = append(data.Vertices, normal[:]...)
				data.Indices = append(data.Indices, uint32(len(weights)))
				weights = append(weights, v.w)
			}
			surface = surface[3:]
		}
		subs = append(subs, sub)
	}
	mesh := shapes.MeshAsset(&data)
	mesh.Materials, mesh.Submeshes = materials, subs
	meshID, modelID := guid(1), guid(2)
	entries = append(entries, pak.Entry{GUID: meshID, Data: assets.EncodeMesh(meshID, mesh)})
	identity := [4]float32{0, 0, 0, 1}
	one := [3]float32{1, 1, 1}
	model := assets.Model{Name: "Riverkin", Nodes: []assets.ModelNode{
		{Name: "Riverkin", Parent: -1, Rotation: identity, Scale: one, Mesh: meshID, Materials: materials},
	}}
	bind := assets.Binding{Node: 0, Vertices: weights}
	var world [len(joints)]vec
	for i, j := range joints {
		parent := int32(-1)
		world[i] = j.offset
		if j.parent >= 0 {
			parent = int32(j.parent + 1)
			world[i] = world[i].Add(world[j.parent])
		}
		model.Nodes = append(model.Nodes, assets.ModelNode{Name: "riverkin:" + j.name, Parent: parent, Translation: j.offset, Rotation: identity, Scale: one})
		bind.Joints = append(bind.Joints, uint32(i+1))
		p := world[i]
		bind.InverseBind = append(bind.InverseBind, mgl32.Translate3D(-p[0], -p[1], -p[2]))
	}
	model.Bindings = []assets.Binding{bind}
	if err := model.Validate(); err != nil {
		return nil, err
	}
	entries = append(entries, pak.Entry{GUID: modelID, Data: assets.EncodeModel(modelID, &model)})
	var out bytes.Buffer
	err := pak.Write(&out, entries)
	return out.Bytes(), err
}

func main() {
	data, err := bake()
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("examples/riverkin/assets.pak", data, 0644); err != nil {
		log.Fatal(err)
	}
}
