package appearance

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

type Fibre string

const (
	Hair Fibre = "hair"
	Brow Fibre = "brow"
	Fur  Fibre = "fur"
)

// Groom imports OBJ polyline guides. Split large assets into patches of
// at most MaxPaletteJoints control points. The card level reuses the rig.
type Groom struct {
	Rig          Rig
	Tubes, Cards gfx.MeshData
	Material     gfx.MaterialDesc // shared by both levels
}

func ImportGroom(src io.Reader, kind Fibre, radius float32) (*Groom, error) {
	if !(radius > 0 && radius <= .1) || (kind != Hair && kind != Brow && kind != Fur) {
		return nil, fmt.Errorf("appearance: invalid groom style")
	}
	g := &Groom{Tubes: gfx.MeshData{Label: string(kind), Format: gfx.MeshPosNormalUVTangent}, Cards: gfx.MeshData{Label: string(kind) + " cards", Format: gfx.MeshPosNormalUVTangent}}
	g.Material = strandMaterial(kind)
	var points []vec
	scan := bufio.NewScanner(src)
	for line := 1; scan.Scan(); line++ {
		text, _, _ := strings.Cut(scan.Text(), "#")
		parts := strings.Fields(text)
		if len(parts) == 0 {
			continue
		}
		bad := func() error { return fmt.Errorf("appearance: invalid %s guide at line %d", kind, line) }
		switch parts[0] {
		case "v":
			if len(parts) < 4 || len(points) >= 65536 {
				return nil, bad()
			}
			var point vec
			for j := range point {
				n, err := strconv.ParseFloat(parts[j+1], 32)
				if err != nil {
					return nil, bad()
				}
				point[j] = float32(n)
			}
			if !bounded(point) {
				return nil, bad()
			}
			points = append(points, point)
		case "l":
			if len(parts) < 3 || len(g.Rig.rest)+len(parts)-1 > gfx.MaxPaletteJoints {
				return nil, bad()
			}
			first := len(g.Rig.rest)
			for i, s := range parts[1:] {
				field, _, _ := strings.Cut(s, "/")
				k, err := strconv.Atoi(field)
				if k < 0 {
					k += len(points) + 1
				}
				if err != nil || k <= 0 || k > len(points) {
					return nil, bad()
				}
				next := g.Rig.point(points[k-1], i == 0)
				if i > 0 {
					g.Rig.connect(next-1, next)
					if g.Rig.links[len(g.Rig.links)-1].rest < 1e-6 {
						return nil, bad()
					}
				}
			}
			g.build(first, radius)
		case "g", "o", "vt", "vn", "s", "mtllib", "usemtl":
		default:
			return nil, bad()
		}
	}
	if err := scan.Err(); err != nil {
		return nil, err
	}
	if len(g.Rig.rest) == 0 {
		return nil, fmt.Errorf("appearance: no hair guides")
	}
	return g, nil
}
func (g *Groom) build(first int, radius float32) {
	path := g.Rig.rest[first:]
	side := vec{1, 0, 0}
	for i, v := range path {
		axis := path[min(i+1, len(path)-1)].Sub(path[max(i-1, 0)])
		if axis.LenSqr() < 1e-12 {
			axis = v.Sub(path[i-1])
		}
		axis = axis.Normalize()
		side = side.Sub(axis.Mul(side.Dot(axis)))
		if side.LenSqr() < 1e-6 {
			side = axis.Cross(vec{0, 0, 1})
			if side.LenSqr() < 1e-6 {
				side = axis.Cross(vec{0, 1, 0})
			}
		}
		side = side.Normalize()
		normal := axis.Cross(side)
		t := float32(i) / float32(len(path)-1)
		width := radius * (1 - .92*t)
		for j := range 4 {
			a := float64(j) * math.Pi / 2
			n := side.Mul(float32(math.Cos(a))).Add(normal.Mul(float32(math.Sin(a))))
			k := vertex(&g.Tubes, v.Add(n.Mul(width)), n, axis, t, float32(j)/4, first+i)
			if i > 0 {
				b := k + 1
				if j == 3 {
					b = k - 3
				}
				g.Tubes.Indices = append(g.Tubes.Indices, k-4, b-4, b, k-4, b, k)
			}
		}
		k := vertex(&g.Cards, v.Sub(side.Mul(width*1.3)), normal, axis, t, 0, first+i)
		vertex(&g.Cards, v.Add(side.Mul(width*1.3)), normal, axis, t, 1, first+i)
		if i > 0 {
			g.Cards.Indices = append(g.Cards.Indices, k-2, k, k+1, k-2, k+1, k-1)
		}
	}
}

func strandMaterial(kind Fibre) gfx.MaterialDesc {
	p := gfx.MaterialParams{BaseColor: vec{.085, .036, .017}.Vec4(1), Roughness: .36}
	p.Optics.Strand = true
	p.Optics.UseDielectricF0 = true
	p.Optics.DielectricF0 = vec{.0465, .0465, .0465}
	return gfx.MaterialDesc{Label: string(kind), Params: p, DoubleSided: true}
}

// FacialMaterials gives independent, editable linear-space starting points.
func FacialMaterials() map[string]gfx.MaterialDesc {
	makeMat := func(label string, color vec, roughness, coat float32, scatter vec) gfx.MaterialDesc {
		return gfx.MaterialDesc{Label: label, Params: gfx.MaterialParams{BaseColor: color.Vec4(1), Roughness: roughness, Clearcoat: coat, Subsurface: scatter}}
	}
	skin := makeMat("skin", vec{.52, .25, .15}, .52, .08, vec{.0035, .0014, .00065})
	skin.Params.Thickness = .008
	iris := makeMat("iris", vec{.028, .072, .042}, .44, .04, vec{})
	iris.Params.Optics.IrisDepth = .18
	iris.Params.Optics.UseDielectricF0 = true
	iris.Params.Optics.DielectricF0 = vec{.006, .006, .006}
	cornea := makeMat("cornea", vec{1, 1, 1}, .035, 1, vec{})
	cornea.Alpha = gfx.AlphaBlend
	cornea.Params.BaseColor[3] = .7
	cornea.Params.GlassIOR = 1.376
	cornea.Params.Thickness = .00055
	cornea.Params.Optics.Transmission = .94
	cornea.NoCastShadows = true
	tears := makeMat("tears", vec{1, 1, 1}, .055, 0, vec{})
	tears.Alpha = gfx.AlphaBlend
	tears.NoCastShadows = true
	tears.Params.GlassIOR = 1.336
	tears.Params.Thickness = .000004
	tears.Params.BaseColor[3] = .4
	tears.Params.Optics.Transmission = .94
	tears.Params.Optics.UseDielectricF0 = true
	tears.Params.Optics.DielectricF0 = vec{.0207, .0207, .0207}
	meniscus := tears
	meniscus.Label = "meniscus"
	meniscus.Params.Thickness = .00018
	meniscus.Params.BaseColor[3] = .75
	return map[string]gfx.MaterialDesc{
		"tears":    tears,
		"meniscus": meniscus,
		"cornea":   cornea,
		"skin":     skin,
		"eye":      makeMat("eye", vec{.68, .73, .69}, .14, 1, vec{.00035, .00024, .00016}),
		"iris":     iris,
		"teeth":    makeMat("teeth", vec{.8, .73, .59}, .29, .4, vec{.0006, .00045, .00025}),
		"hair":     strandMaterial(Hair),
	}
}
