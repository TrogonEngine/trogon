package staticlight

import (
	"context"
	"errors"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/content/assets/bake/gi"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"github.com/trogonengine/trogon/graphics/render/scene/surfaces"
)

func TestBakeRigid(t *testing.T) {
	o := Object{Mesh: shapes.QuadMesh(), Transform: mgl32.Ident4()}
	sky := [3]float32{.5, .25, 1}
	s := Scene{}
	s.Sky = gi.Sky{Horizon: sky, Ground: sky, Zenith: sky}
	if err := s.Add(o); err != nil {
		t.Fatal(err)
	}
	b, err := s.Bake(o, 32, gi.Options{Samples: 4})
	if err != nil {
		t.Fatal(err)
	}
	st, err := surfaces.Inspect(b.Mesh, true, 32, 32)
	if err != nil || st.Triangles != 2 || st.CollapsedUV > 0 {
		t.Fatal(st, err)
	}
	rgba := b.Maps.Energy.Mips[0][(32*2+2)*4:]
	if rgba[0] < 125 || rgba[1] < 62 || rgba[2] < 245 || rgba[3] != 32 {
		t.Fatal(rgba[:4])
	}
	if _, err := Unwrap(o.Mesh, 4); err == nil {
		t.Fatal("too-small atlas accepted")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.BakeContext(ctx, o, 32, gi.Options{}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestEmitterVisibility(t *testing.T) {
	s := Scene{}
	add := func(y, power float32) {
		if err := s.Add(Object{Mesh: shapes.QuadMesh(), Transform: mgl32.Translate3D(0, y, 0).Mul4(mgl32.HomogRotate3DX(3.14159265)), Emission: mgl32.Vec3{power, 0, 0}}); err != nil {
			t.Fatal(err)
		}
	}
	sample := func() float32 {
		b, err := gi.NewSurfaceTracer(&s.Scene, gi.Options{Samples: 256, Bounces: 2})
		if err != nil {
			t.Fatal(err)
		}
		c, _ := b.Sample(mgl32.Vec3{}, mgl32.Vec3{0, 1, 0})
		return c[0]
	}
	add(2, 1)
	if light := sample(); light < .18 || light > .31 {
		t.Fatal(light)
	}
	add(1, 0)
	if light := sample(); light != 0 {
		t.Fatal(light)
	}
}
