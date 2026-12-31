package scene3d

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"math"

	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
)

// WriteGLB exports visible static objects in world space. It shares mesh
// data and embeds PNG textures. Camera and lighting are viewer settings.
func (o *Object) WriteGLB(w io.Writer) error {
	doc := gltf.NewDocument()
	doc.Asset.Generator = "Trogon scene3d"
	type pair struct {
		g *Geometry
		m *Material
	}
	meshes := map[pair]int{}
	materials := map[*Material]int{}
	images := map[*image.NRGBA]int{}
	var err error
	o.walk(o.parentMatrix(), true, func(d drawItem) {
		if err != nil {
			return
		}
		g, m := d.object.Geometry, d.mat
		key := pair{g, m}
		id, ok := meshes[key]
		if !ok {
			mi, ok := materials[m]
			if !ok {
				mi = len(doc.Materials)
				materials[m] = mi
				err = exportMaterial(doc, m, images)
				if err != nil {
					return
				}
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
			prim := &gltf.Primitive{Attributes: attrs, Indices: gltf.Index(modeler.WriteIndices(doc, g.indices)), Material: gltf.Index(mi)}
			id = len(doc.Meshes)
			meshes[key] = id
			doc.Meshes = append(doc.Meshes, &gltf.Mesh{Primitives: []*gltf.Primitive{prim}})
		}
		node := &gltf.Node{Name: d.object.Name, Mesh: gltf.Index(id)}
		for i, v := range d.transform {
			node.Matrix[i] = float64(v)
		}
		doc.Scenes[0].Nodes = append(doc.Scenes[0].Nodes, len(doc.Nodes))
		doc.Nodes = append(doc.Nodes, node)
	})
	if err != nil {
		return err
	}
	if len(doc.Meshes) == 0 {
		return errors.New("scene3d: no visible meshes")
	}
	return gltf.NewEncoder(w).Encode(doc)
}

func exportMaterial(doc *gltf.Document, m *Material, images map[*image.NRGBA]int) error {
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
	for i, k := range m.maps() {
		if k.pixels == nil {
			continue
		}
		id, ok := images[k.pixels]
		if !ok {
			var buf bytes.Buffer
			if err := png.Encode(&buf, k.pixels); err != nil {
				return err
			}
			src, err := modeler.WriteImage(doc, "", "image/png", &buf)
			if err != nil {
				return err
			}
			b := doc.Buffers[0]
			for len(b.Data)%4 != 0 {
				b.Data = append(b.Data, 0)
				b.ByteLength++
			}
			id = len(doc.Textures)
			doc.Textures = append(doc.Textures, &gltf.Texture{Source: gltf.Index(src)})
			images[k.pixels] = id
		}
		info := &gltf.TextureInfo{Index: id, TexCoord: (m.secondary >> i) & 1}
		switch i {
		case 0:
			p.BaseColorTexture = info
		case 1:
			p.MetallicRoughnessTexture = info
		case 2:
			mat.NormalTexture = &gltf.NormalTexture{Index: gltf.Index(id)}
		case 3:
			mat.EmissiveTexture = info
		}
	}
	doc.Materials = append(doc.Materials, mat)
	return nil
}

func (o *Object) faces(visit func(a, b, c Vec3) error) error {
	var err error
	o.walk(o.parentMatrix(), true, func(d drawItem) {
		g := d.object.Geometry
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

// WriteOBJ writes triangle geometry in world units without a material library.
func (o *Object) WriteOBJ(w io.Writer) error {
	return o.faces(func(a, b, c Vec3) error {
		_, err := fmt.Fprintf(w, "v %g %g %g\nv %g %g %g\nv %g %g %g\nf -3 -2 -1\n", a[0], a[1], a[2], b[0], b[1], b[2], c[0], c[1], c[2])
		return err
	})
}

// WriteSTL writes binary STL in world units. No conversion to millimetres is applied.
func (o *Object) WriteSTL(w io.Writer) error {
	var count uint64
	o.walk(o.parentMatrix(), true, func(d drawItem) { count += uint64(d.object.Geometry.Triangles()) })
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
