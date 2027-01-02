package scene3d

import (
	"context"
	"errors"
	"image"
	"strconv"
	"strings"
)

// DecodeOBJ reads points, polylines, polygon meshes, texture coordinates, normals, vertex
// colors and smoothing groups. Pass a resolver for MTL files and textures.
// With a nil resolver, each material name gets a plain editable material.
func DecodeOBJ(ctx context.Context, data []byte, resolve ResourceResolver) (*Object, error) {
	if len(data) > maxFile {
		return nil, errors.New("scene3d: OBJ exceeds 64 MiB")
	}
	d := objReader{
		root:      Group("OBJ"),
		materials: map[string]*Material{},
		textures:  map[string]*image.NRGBA{},
		resources: modelResources{resolve: resolve, remaining: maxFile - len(data)},
	}
	if err := modelLines(ctx, data, func(row []string) error { return d.line(ctx, row) }); err != nil {
		return nil, err
	}
	if err := d.flush(); err != nil {
		return nil, err
	}
	if len(d.root.children) == 0 {
		return nil, errors.New("scene3d: OBJ contains no geometry")
	}
	return d.root, nil
}

type objReader struct {
	root                                        *Object
	name, material                              string
	smoothing, face, vertices, elements, pixels int
	positions, normals                          []Vec3
	uv                                          []Vec2
	colors                                      [][4]float32
	part                                        objPart
	resources                                   modelResources
	materials                                   map[string]*Material
	textures                                    map[string]*image.NRGBA
}

type objPart struct {
	mode               Primitive
	lookup             map[objCorner]uint32
	positions, normals []Vec3
	explicit           []bool
	textures           []Vec2
	colors             [][4]float32
	indices            []uint32
}

type objCorner struct{ position, texture, normal, group int }

func (d *objReader) flush() error {
	p := &d.part
	if len(p.indices) == 0 {
		return nil
	}
	if len(d.root.children) >= 100000 {
		return errors.New("too many OBJ parts")
	}
	m := d.materials[d.material]
	var g *Geometry
	var err error
	if p.mode == TriangleList {
		var tangentUV []Vec2
		if m != nil && m.NormalMap != nil {
			tangentUV, err = m.Transforms[MapNormal].tangentUVs(p.textures)
			if err != nil {
				return err
			}
		}
		g, err = triangles(p.positions, p.normals, p.textures, tangentUV, p.indices)
	} else {
		g, err = primitiveGeometry(p.mode, p.positions, nil, p.textures, p.indices)
	}
	if err != nil {
		return err
	}
	g.colors = p.colors
	if m == nil {
		m = Paint(0xffffff)
		d.materials[d.material] = m
	}
	o := Mesh(g, m)
	o.Name = d.name
	if o.Name == "" {
		o.Name = d.material
	}
	if o.Name == "" {
		o.Name = "Mesh"
	}
	d.root.Add(o)
	d.part = objPart{}
	return nil
}

func (d *objReader) line(ctx context.Context, row []string) error {
	args := row[1:]
	switch row[0] {
	case "v", "vn":
		var v Vec3
		if err := readNumbers(v[:], args); err != nil {
			return err
		}
		if len(d.positions) >= 2_000_000 || len(d.normals) >= 2_000_000 {
			return errors.New("OBJ vector budget exceeded")
		}
		if row[0] == "vn" {
			d.normals = append(d.normals, v)
			return nil
		}
		color := [4]float32{1, 1, 1, 1}
		if len(args) >= 6 {
			if err := readNumbers(color[:3], args[3:]); err != nil {
				return err
			}
			if d.colors == nil {
				d.colors = make([][4]float32, len(d.positions))
				for i := range d.colors {
					d.colors[i] = [4]float32{1, 1, 1, 1}
				}
			}
		}
		if d.colors != nil {
			d.colors = append(d.colors, color)
		}
		d.positions = append(d.positions, v)
	case "vt":
		if len(d.uv) >= 2_000_000 {
			return errors.New("OBJ texture coordinate budget exceeded")
		}
		var uv Vec2
		if err := readNumbers(uv[:], args); err != nil {
			return err
		}
		uv[1] = 1 - uv[1]
		d.uv = append(d.uv, uv)
	case "o", "g", "usemtl":
		if err := d.flush(); err != nil {
			return err
		}
		label := strings.Join(args, " ")
		if row[0] == "usemtl" {
			d.material = label
		} else {
			d.name = label
		}
	case "mtllib":
		if d.resources.resolve != nil {
			library, err := mtlFile(args)
			if err != nil {
				return err
			}
			return d.loadMTL(ctx, library)
		}
	case "s":
		if len(args) != 1 {
			return errors.New("invalid smoothing group")
		}
		switch args[0] {
		case "off", "0":
			d.smoothing = 0
		case "on":
			d.smoothing = 1
		default:
			id, err := strconv.Atoi(args[0])
			if err != nil || id < 1 {
				return errors.New("invalid smoothing group")
			}
			d.smoothing = id
		}
	case "f", "p", "l":
		mode := TriangleList
		if row[0] == "p" {
			mode = PointList
		} else if row[0] == "l" {
			mode = LineList
		}
		if mode != d.part.mode {
			if err := d.flush(); err != nil {
				return err
			}
			d.part.mode = mode
		}
		return d.element(args)
	}
	return nil
}

func objIndex(field string, count int) (int, error) {
	i, err := strconv.Atoi(field)
	if err != nil || i == 0 || i > count || i < -count {
		return 0, errors.New("OBJ index out of range")
	}
	if i < 0 {
		return count + i, nil
	}
	return i - 1, nil
}

func (d *objReader) element(args []string) error {
	switch d.part.mode {
	case PointList:
		if len(args) < 1 {
			return errors.New("empty OBJ point list")
		}
		d.elements += 6 * len(args)
	case LineList:
		if len(args) < 2 {
			return errors.New("short OBJ polyline")
		}
		d.elements += 6 * (len(args) - 1)
	default:
		if len(args) < 3 || len(args) > 1024 {
			return errors.New("expected 3 to 1024 OBJ face corners")
		}
		d.elements += 3 * (len(args) - 2)
	}
	if d.elements > 6_000_000 {
		return errors.New("OBJ index budget exceeded")
	}
	d.face++
	p := &d.part
	if p.lookup == nil {
		p.lookup = map[objCorner]uint32{}
	}
	face := make([]uint32, len(args))
	for i, arg := range args {
		fields := strings.Split(arg, "/")
		if len(fields) > 3 {
			return errors.New("invalid OBJ face corner")
		}
		key := objCorner{texture: -1, normal: -1}
		var err error
		key.position, err = objIndex(fields[0], len(d.positions))
		if err != nil {
			return err
		}
		if len(fields) > 1 && fields[1] != "" {
			key.texture, err = objIndex(fields[1], len(d.uv))
			if err != nil {
				return err
			}
		}
		if len(fields) == 3 && fields[2] != "" {
			key.normal, err = objIndex(fields[2], len(d.normals))
			if err != nil {
				return err
			}
		} else if p.mode == TriangleList {
			key.group = d.smoothing
			if key.group == 0 {
				key.group = -d.face
			}
		}
		index, ok := p.lookup[key]
		if !ok {
			d.vertices++
			if d.vertices > 2_000_000 {
				return errors.New("OBJ vertex budget exceeded")
			}
			index = uint32(len(p.positions))
			p.lookup[key] = index
			p.positions = append(p.positions, d.positions[key.position])
			var n Vec3
			var uv Vec2
			if key.normal >= 0 {
				n = d.normals[key.normal]
			}
			if key.texture >= 0 {
				uv = d.uv[key.texture]
			}
			p.normals = append(p.normals, n)
			p.explicit = append(p.explicit, key.normal >= 0)
			p.textures = append(p.textures, uv)
			if d.colors != nil {
				for len(p.colors) < int(index) {
					p.colors = append(p.colors, [4]float32{1, 1, 1, 1})
				}
				p.colors = append(p.colors, d.colors[key.position])
			}
		}
		face[i] = index
	}
	switch p.mode {
	case PointList:
		p.indices = append(p.indices, face...)
		return nil
	case LineList:
		for i := 1; i < len(face); i++ {
			p.indices = append(p.indices, face[i-1], face[i])
		}
		return nil
	}
	start := len(p.indices)
	if err := p.triangulate(face); err != nil {
		return err
	}
	for j := start; j < len(p.indices); j += 3 {
		t := p.indices[j : j+3]
		a, b, c := p.positions[t[0]], p.positions[t[1]], p.positions[t[2]]
		n := b.Sub(a).Cross(c.Sub(a))
		for _, i := range t {
			if p.explicit[i] {
				continue
			}
			p.normals[i] = p.normals[i].Add(n)
		}
	}
	return nil
}

// Clip ears in the polygon's plane. Keep the original winding and the
// independent normal and UV indices of each corner.
func (p *objPart) triangulate(face []uint32) error {
	if len(face) > 3 {
		origin := p.positions[face[0]]
		var normal Vec3
		for i := 1; i+1 < len(face); i++ {
			a, b := p.positions[face[i]].Sub(origin), p.positions[face[i+1]].Sub(origin)
			normal = normal.Add(a.Cross(b))
		}
		if normal.LenSqr() == 0 || !finite(normal.LenSqr()) {
			return errors.New("degenerate polygon")
		}
		side := func(a, b, c uint32) float32 {
			start := p.positions[a]
			return p.positions[b].Sub(start).Cross(p.positions[c].Sub(start)).Dot(normal)
		}
		for len(face) > 3 {
			found := false
			for i, b := range face {
				a, c := face[(i+len(face)-1)%len(face)], face[(i+1)%len(face)]
				if side(a, b, c) <= 0 {
					continue
				}
				inside := false
				for _, v := range face {
					if v != a && v != b && v != c && side(a, b, v) >= 0 && side(b, c, v) >= 0 && side(c, a, v) >= 0 {
						inside = true
						break
					}
				}
				if inside {
					continue
				}
				p.indices = append(p.indices, a, b, c)
				face = append(face[:i], face[i+1:]...)
				found = true
				break
			}
			if !found {
				return errors.New("cannot triangulate polygon")
			}
		}
	}
	p.indices = append(p.indices, face...)
	return nil
}
