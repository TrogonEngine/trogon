package render

import (
	"fmt"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// GaussianHierarchy owns a spatially clustered copy of a cloud. Its
// immutable nodes can be shared between cameras and frame packets.
type GaussianHierarchy struct {
	nodes  []splatCluster
	leaves []Gaussian
}

type splatCluster struct {
	bvhNode
	coarse    Gaussian
	bounds    mgl32.Vec4
	mass      float64
	splitOnly bool
	edge      bool
}

// NewGaussianHierarchy builds a hierarchy whose representatives match
// the weighted centroid and covariance of their descendants.
func NewGaussianHierarchy(cloud []Gaussian) (*GaussianHierarchy, error) {
	if len(cloud) > math.MaxUint32/2 {
		return nil, gfx.ErrUnsupported
	}
	var tree bvhBuilder
	live := make([]int, 0, len(cloud))
	for i, g := range cloud {
		if _, err := g.billboard(); err != nil {
			return nil, fmt.Errorf("splat %d: %w", i, err)
		}
		if len(g.SH) > 0 {
			if err := validateSH(g.SH); err != nil {
				return nil, err
			}
		}
		if g.Color[3] == 0 {
			continue
		}
		d := 3 * max(g.Scale[0], g.Scale[1], g.Scale[2])
		radius := mgl32.Vec3{d, d, d}
		tree.lo = append(tree.lo, g.Position.Sub(radius))
		tree.hi = append(tree.hi, g.Position.Add(radius))
		live = append(live, i)
	}
	if len(live) == 0 {
		return nil, fmt.Errorf("render: no visible Gaussians")
	}
	tree.build(4)
	h := &GaussianHierarchy{nodes: make([]splatCluster, len(tree.nodes)), leaves: make([]Gaussian, len(live))}
	for i, index := range tree.order {
		g := cloud[live[index]]
		if g.Material != nil {
			m := *g.Material
			g.Material = &m
		}
		g.SH = slices.Clone(g.SH)
		h.leaves[i] = g
	}
	for i := len(tree.nodes) - 1; i >= 0; i-- {
		n := &h.nodes[i]
		n.bvhNode = tree.nodes[i]
		var m splatMoments
		var first mgl32.Vec3
		add := func(g Gaussian, mass float64) {
			tint := g.Color.Vec3()
			if len(g.SH) > 0 {
				for j := range 3 {
					tint[j] *= splatLinear(.5 + gaussianDC*g.SH[0][j])
				}
			}
			if g.Material != nil {
				tint = g.Material.Diffuse
			}
			if m.weight == 0 {
				first = tint
			} else if first.Sub(tint).LenSqr() > .04 {
				n.edge = true
			}
			m.add(g, mass)
		}
		if n.count > 0 {
			for _, g := range h.leaves[n.leftOrFirst:][:n.count] {
				add(g, float64(g.Color[3])*splatArea(g.Scale))
			}
		} else {
			for j := range 2 {
				child := &h.nodes[int(n.leftOrFirst)+j]
				add(child.coarse, child.mass)
				n.edge = n.edge || child.edge
				n.splitOnly = n.splitOnly || child.splitOnly
			}
		}
		n.mass = m.weight
		n.coarse = m.ellipsoid()
		_, err := n.coarse.billboard()
		n.splitOnly = n.splitOnly || m.incompatible || err != nil
		center := n.lo.Mul(.5).Add(n.hi.Mul(.5))
		radius := n.hi.Sub(center).Len()
		scale := n.coarse.Scale
		radius = max(radius, n.coarse.Position.Sub(center).Len()+3*max(scale[0], scale[1], scale[2]))
		if !finite(radius) {
			return nil, fmt.Errorf("render: Gaussian cluster extent overflow")
		}
		n.bounds = center.Vec4(radius)
	}
	return h, nil
}

type splatCamera struct {
	frustum instanceCamera
	x, y, w mgl32.Vec4
	pixels  mgl32.Vec2
}

func splatCameras(p *gfx.FramePacket) []splatCamera {
	views := make([]splatCamera, len(p.Views))
	for i := range p.Views {
		v := &p.Views[i]
		vp := clippedProj(v).Mul4(v.View)
		views[i] = splatCamera{cameraFrustum(vp, false), vp.Row(0), vp.Row(1), vp.Row(3), mgl32.Vec2{float32(v.Width) * .5, float32(v.Height) * .5}}
	}
	return views
}

// Bound the projected radius in pixels, including the change in the
// perspective denominator across the sphere. A cluster straddling the
// eye must descend. Multiple views share the finest required level.
func splatExtent(views []splatCamera, bounds mgl32.Vec4) float32 {
	extent := float32(-1)
	center, radius := bounds.Vec3().Vec4(1), bounds[3]
	for i := range views {
		v := &views[i]
		if !v.frustum.contains(bounds) {
			continue
		}
		w := v.w.Dot(center)
		near := w - radius*v.w.Vec3().Len()
		if near <= 0 {
			return math.MaxFloat32
		}
		x := v.x.Sub(v.w.Mul(v.x.Dot(center)/w)).Vec3().Len() * v.pixels[0]
		y := v.y.Sub(v.w.Mul(v.y.Dot(center)/w)).Vec3().Len() * v.pixels[1]
		extent = max(extent, radius/near*max(x, y))
	}
	return extent
}

// Append chooses levels for the current packet views. Set pixelRadius
// to zero to keep all original visible leaves. The final fifth of each
// level's radius interval blends parent and child opacity.
func (h *GaussianHierarchy) Append(p *gfx.FramePacket, pixelRadius float32) error {
	if p == nil || len(p.Views) == 0 || h == nil || len(h.nodes) == 0 || !finite(pixelRadius) || pixelRadius < 0 {
		return fmt.Errorf("render: Gaussian level selection needs views and a nonnegative pixel radius")
	}
	for _, v := range p.Views {
		if v.Width == 0 || v.Height == 0 {
			return fmt.Errorf("render: Gaussian view has no extent")
		}
	}
	views := splatCameras(p)
	first, band := len(p.Billboards), len(p.GaussianSH)
	materials := len(p.GaussianMaterials)
	if err := h.appendNode(p, views, 0, pixelRadius, 1); err != nil {
		p.Billboards = p.Billboards[:first]
		p.GaussianSH = p.GaussianSH[:band]
		p.GaussianMaterials = p.GaussianMaterials[:materials]
		return err
	}
	return nil
}

func (h *GaussianHierarchy) appendNode(p *gfx.FramePacket, views []splatCamera, i uint32, limit, alpha float32) error {
	n := &h.nodes[i]
	extent := splatExtent(views, n.bounds)
	if extent < 0 {
		return nil
	}
	// A sharp colour boundary should survive until it is subpixel.
	threshold := limit
	if n.edge {
		threshold = min(threshold, .5)
	}
	if !n.splitOnly && extent < threshold {
		f := min(1, 5*(1-extent/threshold))
		f = f * f * (3 - 2*f)
		g := n.coarse
		g.Color[3] *= alpha * f
		if err := AppendGaussians(p, []Gaussian{g}); err != nil {
			return err
		}
		if f >= 1 {
			return nil
		}
		alpha *= 1 - f
	}
	if n.count > 0 {
		points := h.leaves[n.leftOrFirst:][:n.count]
		if alpha == 1 {
			return AppendGaussians(p, points)
		}
		for _, g := range points {
			g.Color[3] *= alpha
			if err := AppendGaussians(p, []Gaussian{g}); err != nil {
				return err
			}
		}
		return nil
	}
	if err := h.appendNode(p, views, n.leftOrFirst, limit, alpha); err != nil {
		return err
	}
	return h.appendNode(p, views, n.leftOrFirst+1, limit, alpha)
}
