//go:build ignore

// Regenerate the pocket robot fixture with go generate ./examples/viewer.
package main

import (
	"bytes"
	"image"
	"image/color"
	"os"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
	s "github.com/trogonengine/trogon/graphics/scene3d"
)

type v = s.Vec3

func check(e error) {
	if e != nil {
		panic(e)
	}
}

func main() {
	root := s.Group("Pip")
	dark, cream, red, cyan := s.Paint(0x152338), s.Paint(0xfff2d9), s.Paint(0xf35327), s.Paint(0x74fff2)
	cyan.Emissive = v{.2, 1, .9}
	red.Metallic, red.Roughness = .26, .28
	badge := s.Paint(0xffffff)
	img := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	for y := range 32 {
		for x := range 32 {
			c := color.NRGBA{20, 38, 54, 255}
			if y > 9 && y < 22 && x > 4 && x < 27 && x%6 != 3 {
				c = color.NRGBA{75, 240, 196, 255}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	badge.BaseMap = img
	// Joint positions in the rest pose. The torso is the common parent.
	pivot := []v{{0, 0, 0}, {0, 1.78, 0}, {-.56, 1.53, 0}, {.56, 1.53, 0}, {-.24, .94, 0}, {.24, .94, 0}}
	var bones []uint16
	part := func(b uint16, name string, geo *s.Geometry, mat *s.Material, x, y, z float32) *s.Object {
		p := s.Mesh(geo, mat)
		p.Name = name
		p.Position = v{x, y, z}
		root.Add(p)
		bones = append(bones, b)
		return p
	}
	box := func(b uint16, name string, mat *s.Material, x, y, z, w, h, d float32) {
		part(b, name, s.Box(w, h, d), mat, x, y, z)
	}
	ball := func(b uint16, name string, mat *s.Material, x, y, z, r float32) {
		part(b, name, s.Sphere(r, 16), mat, x, y, z)
	}
	box(0, "Jacket", red, 0, 1.34, 0, .91, .73, .6)
	box(0, "Battery", badge, 0, 1.43, .31, .43, .20, .04)
	box(0, "Belt", dark, 0, .97, 0, .77, .11, .51)
	part(0, "Collar", s.Cylinder(.23, .18, 24), dark, 0, 1.76, 0)
	box(1, "Helmet", cream, 0, 2.18, 0, 1.31, .70, .79)
	box(1, "Visor", dark, 0, 2.18, .4, 1.17, .49, .08)
	part(1, "Antenna", s.Cylinder(.029, .22, 12), dark, .41, 2.64, 0)
	ball(1, "Beacon", red, .41, 2.79, 0, .096)
	for i, x := range []float32{-1, 1} {
		a, l := uint16(2+i), uint16(4+i)
		box(1, "Eye", cyan, .256*x, 2.18, .45, .115, .245, .025)
		part(1, "Headset", s.Cylinder(.21, .12, 20), red, .707*x, 2.18, 0).Rotation = mgl32.QuatRotate(1.5707963, v{0, 0, 1})
		ball(a, "Shoulder", dark, .575*x, 1.53, 0, .15)
		part(a, "Sleeve", s.Cylinder(.147, .48, 24), cream, .60*x, 1.235, 0)
		ball(a, "Glove", red, .60*x, .92, .03, .18)
		part(l, "Shin", s.Cylinder(.147, .59, 24), dark, .24*x, .62, 0)
		part(l, "Boot", s.Cylinder(.19, .27, 24), cream, .24*x, .39, 0)
		box(l, "Sole", red, .24*x, .18, .064, .408, .21, .57)
	}
	var buf bytes.Buffer
	check(root.WriteGLB(&buf))
	d := new(gltf.Document)
	check(gltf.NewDecoder(&buf).Decode(d))
	d.Scenes[0].Name = "Pip"
	parts := d.Nodes
	d.Nodes = nil
	d.Scenes[0].Nodes = []int{0}
	sk := &gltf.Skin{}
	var inv [][4][4]float32
	for i, p := range pivot {
		d.Nodes = append(d.Nodes, &gltf.Node{Name: []string{"Hip", "Neck", "Left shoulder", "Right shoulder", "Left hip", "Right hip"}[i], Translation: [3]float64{float64(p[0]), float64(p[1]), float64(p[2])}})
		if i > 0 {
			d.Nodes[0].Children = append(d.Nodes[0].Children, i)
		}
		sk.Joints = append(sk.Joints, i)
		inv = append(inv, [4][4]float32{{1, 0, 0, -p[0]}, {0, 1, 0, -p[1]}, {0, 0, 1, -p[2]}, {0, 0, 0, 1}})
	}
	sk.InverseBindMatrices = gltf.Index(modeler.WriteInverseBindMatrices(d, inv))
	d.Skins = []*gltf.Skin{sk}
	var eyes []int
	for i, p := range parts {
		id := len(d.Nodes)
		d.Scenes[0].Nodes = append(d.Scenes[0].Nodes, id)
		d.Nodes = append(d.Nodes, &gltf.Node{Name: p.Name, Mesh: p.Mesh, Skin: gltf.Index(0)})
		prim := d.Meshes[*p.Mesh].Primitives[0]
		attrs := prim.Attributes
		pos, e := modeler.ReadPosition(d, d.Accessors[attrs["POSITION"]], nil)
		check(e)
		normals, e := modeler.ReadNormal(d, d.Accessors[attrs["NORMAL"]], nil)
		check(e)
		var transform s.Mat4
		for j, x := range p.MatrixOrDefault() {
			transform[j] = float32(x)
		}
		joints := make([][4]uint16, len(pos))
		weights := make([][4]float32, len(pos))
		blink := make([][3]float32, len(pos))
		for j, x := range pos {
			blink[j][1] = -x[1] * .9
			pos[j] = transform.Mul4x1(v(x).Vec4(1)).Vec3()
			normals[j] = transform.Mul4x1(v(normals[j]).Vec4(0)).Vec3()
			joints[j][0] = bones[i]
			weights[j][0] = 1
		}
		attrs["POSITION"] = modeler.WritePosition(d, pos)
		attrs["NORMAL"] = modeler.WriteNormal(d, normals)
		attrs["JOINTS_0"] = modeler.WriteJoints(d, joints)
		attrs["WEIGHTS_0"] = modeler.WriteWeights(d, weights)
		if p.Name == "Eye" {
			prim.Targets = []gltf.PrimitiveAttributes{{"POSITION": modeler.WritePosition(d, blink)}}
			eyes = append(eyes, id)
		}
	}
	// Export the studio rig alongside the character. The portrait camera
	// rides the hip joint, and the blue fill moves in both clips.
	d.Cameras = []*gltf.Camera{
		{Name: "Portrait", Type: "perspective", Perspective: &gltf.Perspective{Yfov: .61, Znear: .05}},
		{Name: "Profile", Type: "orthographic", Orthographic: &gltf.Orthographic{Xmag: 2.2, Ymag: 1.72, Znear: 0, Zfar: 30}},
	}
	const lights = "KHR_lights_punctual"
	d.ExtensionsUsed = append(d.ExtensionsUsed, lights)
	d.Extensions = gltf.Extensions{lights: map[string]any{"lights": []any{
		map[string]any{"name": "Fill", "type": "point", "color": s.RGB(0x63d2ff).Vec3(), "intensity": 3, "range": 6},
		map[string]any{"name": "Rim", "type": "spot", "color": s.RGB(0xffb272).Vec3(), "intensity": 9, "range": 7, "spot": map[string]float32{"innerConeAngle": .28, "outerConeAngle": .85}},
		map[string]any{"name": "Key", "type": "directional", "intensity": 3},
	}}}
	rigNode := func(name string, pos, aim v, camera, light int, parent int) int {
		q := mgl32.Mat4ToQuat(mgl32.LookAtV(pos, aim, v{0, 1, 0}).Inv()).Normalize()
		n := &gltf.Node{Name: name, Translation: [3]float64{float64(pos[0]), float64(pos[1]), float64(pos[2])}, Rotation: [4]float64{float64(q.V[0]), float64(q.V[1]), float64(q.V[2]), float64(q.W)}}
		if camera >= 0 {
			n.Camera = gltf.Index(camera)
		}
		if light >= 0 {
			n.Extensions = gltf.Extensions{lights: map[string]int{"light": light}}
		}
		id := len(d.Nodes)
		d.Nodes = append(d.Nodes, n)
		if parent >= 0 {
			d.Nodes[parent].Children = append(d.Nodes[parent].Children, id)
		} else {
			d.Scenes[0].Nodes = append(d.Scenes[0].Nodes, id)
		}
		return id
	}
	rigNode("Portrait", v{.45, 2.30, 3}, v{0, 1.99, 0}, 0, -1, 0)
	rigNode("Profile", v{5, 1.7, 1.2}, v{0, 1.45, 0}, 1, -1, -1)
	fill := rigNode("Fill", v{-1.65, 1.5, 1.5}, v{0, 1, 0}, -1, 0, -1)
	rigNode("Rim", v{1, 3, -1}, v{0, 2, 0}, -1, 1, -1)
	rigNode("Key", v{.44, .78, .8}, v{}, -1, 2, -1)
	for k, name := range []string{"Walk", "Wave"} {
		clip := &gltf.Animation{Name: name}
		d.Animations = append(d.Animations, clip)
		channel := func(node int, path gltf.TRSProperty, times []float32, keys any) {
			in := modeler.WriteAccessor(d, gltf.TargetNone, times)
			d.Accessors[in].Min = []float64{0}
			d.Accessors[in].Max = []float64{float64(times[len(times)-1])}
			clip.Channels = append(clip.Channels, &gltf.AnimationChannel{Sampler: len(clip.Samplers), Target: gltf.AnimationChannelTarget{Node: gltf.Index(node), Path: path}})
			clip.Samplers = append(clip.Samplers, &gltf.AnimationSampler{Input: in, Output: modeler.WriteAccessor(d, gltf.TargetNone, keys)})
		}
		duration := []float32{1.2, 2.4}[k]
		rotate := func(node int, axis v, degrees ...float32) {
			var times []float32
			var keys [][4]float32
			for j, a := range degrees {
				times = append(times, duration*float32(j)/float32(len(degrees)-1))
				q := mgl32.QuatRotate(mgl32.DegToRad(a), axis)
				keys = append(keys, q.V.Vec4(q.W))
			}
			channel(node, gltf.TRSRotation, times, keys)
		}
		if k == 0 {
			for i, sign := range []float32{1, -1} {
				rotate(i+2, v{sign, 0, 0}, -32, 0, 32, 0, -32)
				rotate(i+4, v{sign, 0, 0}, 30, 0, -30, 0, 30)
			}
			rotate(1, v{0, 1, 0}, -8, 0, 8, 0, -8)
			channel(0, gltf.TRSTranslation, []float32{0, .3, .6, .9, 1.2}, [][3]float32{{0, 0, 0}, {0, .06, 0}, {0, 0, 0}, {0, .06, 0}, {0, 0, 0}})
		} else {
			rotate(3, v{0, 0, 1}, 8, 65, 137, 106, 137, 106, 137, 65, 8)
			rotate(1, v{0, 0, 1}, 0, 10, 7, 10, 0)
		}
		channel(fill, gltf.TRSTranslation, []float32{0, duration * .25, duration * .5, duration * .75, duration}, [][3]float32{
			{-1.65, 1.5, 1.5}, {-1.65, 2.3, 1.5}, {-1.65, 1.5, 1.5}, {-1.65, .7, 1.5}, {-1.65, 1.5, 1.5},
		})
		for _, id := range eyes {
			channel(id, gltf.TRSWeights, []float32{0, .82, .89, .96, duration}, []float32{0, 0, 1, 0, 0})
		}
	}
	f, e := os.Create("pip.glb")
	check(e)
	check(gltf.NewEncoder(f).Encode(d))
	check(f.Close())
}
