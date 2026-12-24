package assets

import (
	"bytes"
	"errors"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

func TestCameraProjection(t *testing.T) {
	for _, c := range []ModelCamera{
		{Near: .1, FovY: 1},
		{Near: .5, Far: 20, FovY: 1, Aspect: 1.4},
		{Kind: ModelCameraOrthographic, Near: 0, Far: 100, XMag: 2, YMag: 1},
	} {
		m, err := c.Projection(2)
		if err != nil {
			t.Fatal(err)
		}
		depth := func(z float32) float32 {
			p := m.Mul4x1(mgl32.Vec4{0, 0, -z, 1})
			return p[2] / p[3]
		}
		far := c.Far
		if far == 0 {
			far = 1e8
		}
		if math.Abs(float64(depth(c.Near)-1)) > 1e-6 || math.Abs(float64(depth(far))) > 1e-6 {
			t.Fatal(c, m)
		}
		aspect := c.Aspect
		if aspect == 0 {
			aspect = 2
		}
		if math.Abs(float64(m[5]/m[0]-aspect)) > 1e-6 {
			t.Fatal(c, m)
		}
	}
}

func TestInvalidCameraChunk(t *testing.T) {
	m := Model{Nodes: []ModelNode{{Parent: -1, Camera: &ModelCamera{FovY: 1, Near: .1, Name: "rig"}}}}
	raw := m.encodeCameras()
	check := func(b []byte) {
		t.Helper()
		if err := m.decodeCameras(b, DefaultLimits()); !errors.Is(err, ErrCorrupt) {
			t.Fatal(len(b), err)
		}
	}
	for i := 1; i < len(raw); i++ {
		check(raw[:i])
	}
	check(append(bytes.Clone(raw), raw...))
	raw[0] = 1
	check(raw)
}
