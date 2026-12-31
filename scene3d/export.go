package scene3d

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
)

// WriteGLB exports visible static objects in world space. It shares mesh
// data and embeds PNG textures. Camera and lighting are viewer settings.
func (o *Object) WriteGLB(w io.Writer) error {
	return o.writeModel(w, false, true, nil)
}

// WriteSceneGLB saves the visible hierarchy, skins, morphs, clips and shader graphs.
// Graphs and their live inputs use optional Trogon metadata.
// Include the model root to retain its mixer and all joints. Use WriteGLB
// to export only the current pose.
func (o *Object) WriteSceneGLB(w io.Writer) error {
	return o.writeModel(w, true, true, nil)
}

// WriteSceneGLTF writes the same hierarchy as WriteSceneGLB in a single
// JSON document. Buffers and images travel with the model as base64.
func (o *Object) WriteSceneGLTF(w io.Writer) error {
	return o.writeModel(w, true, false, nil)
}

func (o *Object) writeModel(w io.Writer, hierarchy, binaryFile bool, motion *vertexBake) error {
	doc := gltf.NewDocument()
	doc.Asset.Generator = "Trogon scene3d"
	type pair struct {
		g *Geometry
		m *Material
		t *variantMaterials
	}
	meshes := map[pair]int{}
	materials := map[*Material]int{}
	images := &textureWriter{}
	var variants variantWriter
	var vertexPrograms []*vertexProgram
	materialID := func(m *Material) (int, error) {
		if m == nil {
			m = white
		}
		if id, ok := materials[m]; ok {
			return id, nil
		}
		id := len(doc.Materials)
		if err := exportMaterial(doc, m, images, hierarchy); err != nil {
			return 0, err
		}
		materials[m] = id
		return id, nil
	}
	nodes := map[*Object]int{}
	var mixers []*Mixer
	var baked deformationExport
	var attachments attachmentWriter
	var err error
	skins := map[*skin]int{}
	morphNodes := map[*float32][]int{}
	addNode := func(part *Object, transform Mat4) *gltf.Node {
		node := &gltf.Node{Name: part.Name}
		if hierarchy && part.matrix == mgl32.Ident4() && (part != o || part.parentMatrix() == mgl32.Ident4()) {
			writeTRS(node, part.Position, part.Rotation, part.Scale)
		} else {
			for i, v := range transform {
				node.Matrix[i] = float64(v)
			}
		}
		index := len(doc.Nodes)
		// glTF applies the joint hierarchy directly to skinned vertices.
		// Keep the authored transform nodes, but put their identity mesh
		// primitives at scene level so no importer applies a parent twice.
		skinLeaf := part.skin != nil && !part.bakeAnimation() && part.skin.mesh == part.parent && len(part.children) == 0 && transform == mgl32.Ident4()
		if hierarchy && part != o && !skinLeaf {
			parent := doc.Nodes[nodes[part.parent]]
			parent.Children = append(parent.Children, index)
		} else {
			doc.Scenes[0].Nodes = append(doc.Scenes[0].Nodes, index)
		}
		nodes[part] = index
		doc.Nodes = append(doc.Nodes, node)
		return node
	}
	if hierarchy {
		doc.Scenes[0].Name = o.Name
		// Reserve the morph budget already used by ordinary exported primitives.
		reserved := map[pair]bool{}
		var visit func(*Object, Mat4)
		visit = func(part *Object, transform Mat4) {
			if part.Hidden {
				return
			}
			if err != nil {
				return
			}
			if err = variants.add(part.Variants); err != nil {
				return
			}
			if g := part.Geometry; g != nil && len(g.morphs) > 0 && !part.bakeAnimation() {
				key := pair{g, part.Material, variants.parts[part]}
				if !reserved[key] {
					reserved[key] = true
					baked.deltas += len(g.morphs) * (len(g.vertices) / stride)
				}
			}
			n := addNode(part, transform)
			err = attachments.add(doc, n, part)
			if part.Mixer != nil {
				mixers = append(mixers, part.Mixer)
			}
			for _, child := range part.children {
				visit(child, child.local())
			}
		}
		visit(o, o.world())
	}
	o.walkMeshes(o.parentMatrix(), true, hierarchy, func(d drawItem) {
		if err != nil {
			return
		}
		g, m := d.geometry, d.mat
		sk := d.object.skin
		bake := d.object.bakeAnimation()
		var samples frameSequence
		var motionWeights []float32
		if motion != nil && g.program != nil {
			g, motionWeights, err = motion.frames(d.object, &baked, &samples)
			if err != nil {
				return
			}
		}
		if !hierarchy {
			g = d.object.posed()
		} else if bake {
			g, err = baked.bake(d.object, nodes[d.object], mixers, &samples)
			if err != nil {
				return
			}
		}
		targetCount := len(g.morphs) + len(samples.times)
		t := variants.parts[d.object]
		if t != nil {
			m = t.base
		}
		key := pair{g, m, t}
		id, ok := meshes[key]
		if !ok {
			mi, e := materialID(m)
			if e != nil {
				err = e
				return
			}
			n := len(g.vertices) / stride
			pos, norm, uv := make([][3]float32, n), make([][3]float32, n), make([][2]float32, n)
			for i := range n {
				v := g.vertices[i*stride:]
				copy(pos[i][:], v)
				copy(norm[i][:], v[3:])
				copy(uv[i][:], v[6:])
			}
			attrs := gltf.PrimitiveAttributes{"POSITION": modeler.WritePosition(doc, pos), "NORMAL": modeler.WriteNormal(doc, norm), "TEXCOORD_0": modeler.WriteTextureCoord(doc, uv)}
			// Keep the basis used for a mirrored or transformed normal map.
			// For deforming meshes with changing UVs the importer may need
			// to regenerate that basis for each pose.
			usesBasis := m.NormalMap != nil || m.CoatNormalMap != nil || m.AnisotropyMap != nil
			if g.authoredTangents || (usesBasis && g.primitive == TriangleList && targetCount == 0) {
				tangents := make([][4]float32, n)
				for i := range tangents {
					copy(tangents[i][:], g.vertices[i*stride+8:i*stride+12])
				}
				attrs["TANGENT"] = modeler.WriteTangent(doc, tangents)
			}
			if g.uv1 != nil {
				uv1 := make([][2]float32, n)
				for i, v := range g.uv1 {
					uv1[i] = v
				}
				attrs["TEXCOORD_1"] = modeler.WriteTextureCoord(doc, uv1)
			}
			if g.colors != nil {
				attrs["COLOR_0"] = modeler.WriteColor(doc, g.colors)
			}
			prim := &gltf.Primitive{Mode: gltf.PrimitiveMode(g.primitive), Attributes: attrs, Indices: gltf.Index(modeler.WriteIndices(doc, g.indices)), Material: gltf.Index(mi)}
			if hierarchy {
				g.writeDeformation(doc, prim)
				if len(samples.times) != 0 {
					samples.write(doc, prim, g)
				}
				if g.program != nil {
					prim.Extras = map[string]any{"trogon": map[string]any{"vertexGraph": g.program.graph}}
					vertexPrograms = append(vertexPrograms, g.program)
				}
				if err = variants.write(doc, prim, t, materialID); err != nil {
					return
				}
			}
			id = len(doc.Meshes)
			meshes[key] = id
			doc.Meshes = append(doc.Meshes, &gltf.Mesh{Primitives: []*gltf.Primitive{prim}})
		}
		var node *gltf.Node
		if hierarchy {
			index := nodes[d.object]
			node = doc.Nodes[index]
			if sk != nil && !bake {
				sid, ok := skins[sk]
				if !ok {
					sid = len(doc.Skins)
					skins[sk] = sid
					if err = sk.writeGLB(doc, nodes); err != nil {
						return
					}
				}
				node.Skin = gltf.Index(sid)
			}
			if motionWeights != nil {
				emitAnimation(doc, &motion.clip, []int{index}, gltf.TRSWeights, gltf.InterpolationLinear, motion.times, motionWeights)
				for _, w := range motionWeights[:targetCount] {
					node.Weights = append(node.Weights, float64(w))
				}
			} else if bake {
				node.Weights = make([]float64, targetCount)
			} else if g.program != nil && !g.program.direct {
				var scratch vertexWeights
				for _, w := range d.object.poseWeights(&scratch) {
					node.Weights = append(node.Weights, float64(w))
				}
			} else if len(g.morphs) > 0 {
				if len(d.object.Weights) != len(g.morphs) {
					err = errors.New("scene3d: morph weight count changed")
					return
				}
				key := &d.object.Weights[0]
				morphNodes[key] = append(morphNodes[key], index)
				for _, w := range d.object.Weights {
					node.Weights = append(node.Weights, float64(w))
				}
			}
		} else {
			node = addNode(d.object, d.transform)
		}
		node.Mesh = gltf.Index(id)
	})
	if err != nil {
		return err
	}
	if len(doc.Meshes) == 0 {
		return errors.New("scene3d: no visible meshes")
	}
	if motion != nil {
		if len(motion.clip.Channels) == 0 {
			return errors.New("scene3d: no visible vertex graphs to bake")
		}
		doc.Animations = append(doc.Animations, &motion.clip)
	}
	for _, mix := range mixers {
		if err := mix.writeGLB(doc, nodes, morphNodes, baked.tracks[mix]); err != nil {
			return err
		}
	}
	if hierarchy {
		if err := o.writeShaderInputs(doc.Scenes[0], materials, vertexPrograms); err != nil {
			return err
		}
	}
	return encodeScene(w, doc, binaryFile)
}

func exportMaterial(doc *gltf.Document, m *Material, images *textureWriter, hierarchy bool) error {
	var base [4]float64
	for i, f := range m.Base {
		base[i] = float64(f)
	}
	metallic, rough := float64(m.Metallic), float64(m.Roughness)
	p := &gltf.PBRMetallicRoughness{BaseColorFactor: &base, MetallicFactor: &metallic, RoughnessFactor: &rough}
	mat := &gltf.Material{PBRMetallicRoughness: p, DoubleSided: m.DoubleSided}
	for i, f := range m.Emissive {
		mat.EmissiveFactor[i] = float64(f)
	}
	if m.Blend {
		mat.AlphaMode = gltf.AlphaBlend
	} else if m.AlphaCutoff > 0 {
		cut := float64(m.AlphaCutoff)
		mat.AlphaMode = gltf.AlphaMask
		mat.AlphaCutoff = &cut
	}
	if err := m.writeMaterialExtras(doc, mat, images, hierarchy); err != nil {
		return err
	}
	m.writeSurface(doc, mat)
	if err := m.writeMaps(doc, mat, images); err != nil {
		return err
	}
	doc.Materials = append(doc.Materials, mat)
	return nil
}

func (o *Object) faces(visit func(a, b, c Vec3) error) error {
	var err error
	o.walk(o.parentMatrix(), true, func(d drawItem) {
		if d.geometry.primitive != TriangleList {
			return
		}
		g := d.object.posed()
		point := func(i int) Vec3 { return d.transform.Mul4x1(g.point(g.indices[i]).Vec4(1)).Vec3() }
		mirrored := d.transform.Det() < 0
		for i := 0; i < len(g.indices) && err == nil; i += 3 {
			a, b, c := point(i), point(i+1), point(i+2)
			if mirrored {
				b, c = c, b
			}
			err = visit(a, b, c)
		}
	})
	return err
}

func (d drawItem) vertexColor(i uint32) Color {
	c := d.mat.Base
	if d.geometry.colors != nil {
		for j, v := range d.geometry.colors[i] {
			c[j] *= v
		}
	}
	return c
}

// WriteOBJ writes points, lines and triangles in world units without a material library.
func (o *Object) WriteOBJ(w io.Writer) error {
	var err error
	o.walk(o.parentMatrix(), true, func(d drawItem) {
		if err != nil || d.geometry.primitive == TriangleList {
			return
		}
		g := d.object.posed()
		n := len(g.vertices) / stride
		for i := range n {
			p := d.transform.Mul4x1(g.point(uint32(i)).Vec4(1))
			c := d.vertexColor(uint32(i))
			if _, err = fmt.Fprintf(w, "v %g %g %g %g %g %g\n", p[0], p[1], p[2], c[0], c[1], c[2]); err != nil {
				return
			}
		}
		for i := range g.Points() + g.Lines() {
			a, b := g.endpoints(i)
			if g.primitive == PointList {
				_, err = fmt.Fprintf(w, "p %d\n", int(a)-n)
			} else {
				_, err = fmt.Fprintf(w, "l %d %d\n", int(a)-n, int(b)-n)
			}
			if err != nil {
				return
			}
		}
	})
	if err != nil {
		return err
	}
	return o.faces(func(a, b, c Vec3) error {
		_, err := fmt.Fprintf(w, "v %g %g %g\nv %g %g %g\nv %g %g %g\nf -3 -2 -1\n", a[0], a[1], a[2], b[0], b[1], b[2], c[0], c[1], c[2])
		return err
	})
}

// WriteSTL writes binary STL in world units. No conversion to millimetres is applied.
func (o *Object) WriteSTL(w io.Writer) error {
	var count uint64
	o.walk(o.parentMatrix(), true, func(d drawItem) { count += uint64(d.object.Geometry.Triangles()) })
	if count == 0 {
		return errors.New("scene3d: STL requires triangle geometry")
	}
	if count > math.MaxUint32 {
		return errors.New("scene3d: too many STL triangles")
	}
	var header [84]byte
	binary.LittleEndian.PutUint32(header[80:], uint32(count))
	if _, err := w.Write(header[:]); err != nil {
		return err
	}
	return o.faces(func(a, b, c Vec3) error {
		var block [50]byte
		normal := unit(b.Sub(a).Cross(c.Sub(a)), Vec3{})
		for i, v := range []Vec3{normal, a, b, c} {
			for j, f := range v {
				binary.LittleEndian.PutUint32(block[i*12+j*4:], math.Float32bits(f))
			}
		}
		_, err := w.Write(block[:])
		return err
	})
}
