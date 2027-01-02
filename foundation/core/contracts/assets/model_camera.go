package assets

import (
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// ChunkModelCameras stores projections by node in ascending node order.
var ChunkModelCameras = TagOf("CAMR")

type ModelCameraKind uint32

const (
	ModelCameraPerspective ModelCameraKind = iota
	ModelCameraOrthographic
)

// ModelCamera looks down its node's local -Z with +Y up. Near, Far and
// the orthographic half-extents are metres. For perspective, Aspect zero
// follows the viewport and Far zero means an infinite far plane.
type ModelCamera struct {
	Name         string
	Kind         ModelCameraKind
	Near, Far    float32
	FovY, Aspect float32
	XMag, YMag   float32
}

func (c ModelCamera) Validate() error {
	for _, v := range [...]float32{c.Near, c.Far, c.FovY, c.Aspect, c.XMag, c.YMag} {
		if !(v >= 0 && v <= math.MaxFloat32) {
			return fmt.Errorf("%w: invalid camera parameter", ErrCorrupt)
		}
	}
	switch c.Kind {
	case ModelCameraPerspective:
		if c.Near > 0 && (c.Far == 0 || c.Far > c.Near) && c.FovY > 0 && float64(c.FovY) < math.Pi && c.XMag == 0 && c.YMag == 0 {
			return nil
		}
	case ModelCameraOrthographic:
		if c.Far > c.Near && c.XMag > 0 && c.YMag > 0 && c.FovY == 0 && c.Aspect == 0 {
			return nil
		}
	}
	return fmt.Errorf("%w: invalid camera projection", ErrCorrupt)
}

func (m *Model) encodeCameras() []byte {
	var e enc
	for i, n := range m.Nodes {
		c := n.Camera
		if c == nil {
			continue
		}
		e.u32(uint32(i))
		e.u32(uint32(c.Kind))
		e.str(c.Name)
		e.f32(c.Near)
		e.f32(c.Far)
		e.f32(c.FovY)
		e.f32(c.Aspect)
		e.f32(c.XMag)
		e.f32(c.YMag)
	}
	return e.b
}

func (m *Model) decodeCameras(raw []byte, lim Limits) error {
	d := dec{b: raw, maxStr: lim.MaxStringBytes}
	var next uint64
	for d.off < len(raw) && d.err == nil {
		i := uint64(d.u32())
		if i < next || i >= uint64(len(m.Nodes)) {
			d.fail("invalid camera node %d", i)
			break
		}
		next = i + 1
		m.Nodes[i].Camera = &ModelCamera{Kind: ModelCameraKind(d.u32()), Name: d.str(), Near: d.f32(), Far: d.f32(), FovY: d.f32(), Aspect: d.f32(), XMag: d.f32(), YMag: d.f32()}
	}
	return d.err
}

// Projection returns the right-handed reverse-Z matrix for a frame view.
// viewportAspect is used only for a perspective camera with no authored aspect.
func (c ModelCamera) Projection(viewportAspect float32) (mgl32.Mat4, error) {
	if err := c.Validate(); err != nil {
		return mgl32.Mat4{}, err
	}
	if c.Kind == ModelCameraOrthographic {
		span := c.Far - c.Near
		return mgl32.Mat4{0: 1 / c.XMag, 5: 1 / c.YMag, 10: 1 / span, 14: c.Far / span, 15: 1}, nil
	}
	aspect := c.Aspect
	if aspect == 0 {
		aspect = viewportAspect
	}
	if !(aspect > 0 && aspect <= math.MaxFloat32) {
		return mgl32.Mat4{}, fmt.Errorf("%w: invalid viewport aspect", ErrCorrupt)
	}
	m := gfx.PerspectiveReverseZ(c.FovY, aspect, c.Near)
	if c.Far != 0 {
		m[10] = c.Near / (c.Far - c.Near)
		m[14] = m[10] * c.Far
	}
	return m, nil
}
