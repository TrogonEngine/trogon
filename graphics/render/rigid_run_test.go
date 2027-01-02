package render

import (
	"bytes"
	"math"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
)

// Each block has a common basis but different translations, colours and
// light channels. Some blocks recur after other groups in packet order.
func rigidPacket(t testing.TB, r *Renderer, n int) *gfx.FramePacket {
	t.Helper()
	mesh, err := r.CreateMesh(cube())
	if err != nil {
		t.Fatal(err)
	}
	d := defaultMaterialDesc()
	d.NoCastShadows = true
	mat, err := r.CreateMaterial(&d)
	if err != nil {
		t.Fatal(err)
	}
	p := packet([]gfx.MeshID{mesh}, n)
	for i := range p.Instances {
		in := &p.Instances[i]
		block := i / 32
		if block%3 == 1 {
			in.Material = mat
		}
		sx := float32(1)
		if block%2 != 0 {
			sx = -1
		}
		in.Transform = mgl32.Scale3D(sx, 2, .5)
		in.Transform[4] = .125
		in.Transform[12], in.Transform[14] = float32(i%64)-32, -24
		if i%5 == 0 {
			in.Transform[12] += 500
		}
		in.Color[1] = float32(i%11) / 10
		in.Channels = uint8(i)
		in.ReflectInWater = i%35 == 0
		if i%67 == 0 {
			in.Fade = .25
		}
	}
	return p
}

func TestRigidRunParity(t *testing.T) {
	r, dev := newRenderer(t, null.Config{}, Config{})
	defer closeAll(t, r, dev)
	p := rigidPacket(t, r, 517)
	// Interrupt otherwise matching blocks inside the lookahead window.
	p.Instances[3].Submesh = 17
	p.Instances[68].Transform[0] *= -1
	p.Instances[99].Transform = mgl32.Mat4{}
	p.Instances[100].Transform[1] = math.Float32frombits(1 << 31)
	p.Instances[101].Material = p.Instances[0].Material
	p.Instances[132].Mesh = 0
	for frame := range 5 {
		switch frame {
		case 1:
			p.Views[0].View = mgl32.Translate3D(-500, 0, 0)
		case 2:
			p.Sun.Shadows = true
		case 3:
			p.Sun.Shadows = false
			p.Probes = []gfx.ProbePlacement{{}}
		case 4:
			p.Probes = nil
			p.Views[0].View = mgl32.Ident4()
			p.Instances[40].Transform[12] = 2
		}
		// Indexing keeps per-slot collection. Below indexThreshold it
		// neither builds a tree nor rejects a candidate ahead of time.
		r.cfg.AutoInstanceIndex = true
		if err := r.prepareInstances(p); err != nil {
			t.Fatal(err)
		}
		order, batches := slices.Clone(r.order), slices.Clone(r.batches)
		bounds, mirror := slices.Clone(r.spheres), slices.Clone(r.mirror)
		data := slices.Clone(r.instData)
		if len(order) == 0 || len(batches) < 2 {
			t.Fatal("expected multiple draw groups")
		}
		r.cfg.AutoInstanceIndex = false
		r.instValid = 0
		clear(r.spheres)
		clear(r.mirror)
		clear(r.instData)
		if err := r.prepareInstances(p); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(order, r.order) || !slices.Equal(batches, r.batches) || !bytes.Equal(data, r.instData) {
			t.Fatalf("frame %d: order, batches or GPU records changed", frame)
		}
		for _, i := range order {
			if r.mirror[i] != mirror[i] || r.instLOD[i] != 0 {
				t.Fatalf("frame %d slot %d: winding or level changed", frame, i)
			}
			for k, v := range bounds[i] {
				if math.Float32bits(v) != math.Float32bits(r.spheres[i][k]) {
					t.Fatalf("frame %d slot %d: sphere %v, want %v", frame, i, r.spheres[i], bounds[i])
				}
			}
		}
	}
}

func BenchmarkRigidRuns(b *testing.B) {
	r, dev := newRenderer(b, null.Config{}, Config{})
	defer closeAll(b, r, dev)
	p := rigidPacket(b, r, 16384)
	if err := r.PrewarmBuiltins(); err != nil {
		b.Fatal(err)
	}
	if err := r.Render(p); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for tick := 0; b.Loop(); tick++ {
		p.Views[0].View = mgl32.Translate3D(float32(tick%64)-32, 0, 0)
		if err := r.Render(p); err != nil {
			b.Fatal(err)
		}
	}
}
