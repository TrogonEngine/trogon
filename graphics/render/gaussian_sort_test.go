package render

import (
	"encoding/binary"
	"math"
	"math/rand/v2"
	"os"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestPackedSplatOrder(t *testing.T) {
	absInt := func(x int) int { return max(x, -x) }
	if testing.Short() || !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("desktop GPU")
	}
	const side = 128
	s := newStage(t, side, side, Config{AntiAliasing: AAOff, DisableRayTracing: true, NoBackgroundPrewarm: true})
	r, p := s.r, s.p
	p.Views = append(p.Views, p.Views[0])
	n := 4359
	radius := float32(.035)
	if os.Getenv("TROGON_TEST_MILLION") == "1" {
		n = 1000000
		radius = .002
	}
	rng := rand.New(rand.NewPCG(1, 2))
	cloud := make([]Gaussian, n)
	for i := range cloud {
		// A uniform depth slice stresses stable ties across tile boundaries.
		pos := mgl32.Vec3{rng.Float32()*7 - 3.5, rng.Float32()*6 - 3, rng.Float32()*5 - 2.5}
		if i < 1024 {
			pos[2] = 0
		}
		a := float32(.48)
		if i%101 == 0 {
			a = 0
		}
		cloud[i] = Gaussian{Position: pos, Scale: mgl32.Vec3{radius, radius * .45, radius * .8}, Color: mgl32.Vec4{rng.Float32(), rng.Float32(), rng.Float32(), a}}
	}
	data, err := EncodeCompressedPLY(cloud)
	if err != nil {
		t.Fatal(err)
	}
	id, err := r.AppendCompressedPLY(p, data)
	if err != nil {
		t.Fatal(err)
	}
	defer r.DestroyTexture(id)
	size := r.splatSort.clouds[id]
	reader := r.dev.(gfx.BufferReader)
	for turn := range 3 {
		for view := range p.Views {
			a := float64(view)*2.2 + float64(turn)*.59
			eye := mgl32.Vec3{float32(math.Sin(a)) * 4, 0, float32(math.Cos(a)) * 4}
			p.Views[view].View = mgl32.LookAtV(eye, mgl32.Vec3{}, mgl32.Vec3{0, 1, 0})
		}
		p.Frame++
		s.finish()
		if r.instValid != 0 || len(r.quadOrder) != 0 || len(r.quadRuns) != 2 || r.quadRuns[0].deviceCloud != id {
			t.Fatal("CPU instance data on GPU path", r.instValid, len(r.quadOrder), r.quadRuns)
		}
		var pixels, order [2][]byte
		for view := range p.Views {
			b := r.views[view].splatOrder
			var args [16]byte
			if err := reader.ReadBuffer(b.draw, 0, args[:]); err != nil {
				t.Fatal(err)
			}
			count := int(binary.LittleEndian.Uint32(args[4:]))
			if count <= 0 || count > size.live || args[0] != 6 {
				t.Fatal(view, count, args)
			}
			order[view] = make([]byte, count*4)
			if err := reader.ReadBuffer(b.indices, 0, order[view]); err != nil {
				t.Fatal(err)
			}
			pixels[view] = make([]byte, side*side*4)
			if err := r.ReadView(view, pixels[view]); err != nil {
				t.Fatal(err)
			}
		}
		measure := func() (time.Duration, int) {
			r.instData = r.instData[:cap(r.instData)]
			var uploads instanceUploads
			start := time.Now()
			used := r.packQuads(p, &uploads, 0)
			elapsed := time.Since(start)
			sent := 0
			for _, span := range uploads.spans[:uploads.count] {
				sent += span.end - span.start
			}
			if used != sent {
				t.Fatal(used, sent)
			}
			return elapsed, sent
		}
		fast, upload := measure()
		if upload != 0 {
			t.Fatal(upload)
		}
		delete(r.splatSort.clouds, id)
		slow, reference := measure()
		t.Logf("turn %d two cameras, %d splats. packQuads CPU time %v -> %v, bytes %d -> %d", turn, n, slow, fast, reference, upload)
		p.Frame++
		s.finish()
		at := 0
		for view := range p.Views {
			run := r.quadRuns[view]
			if run.deviceCloud != 0 || absInt(int(run.size)-len(order[view])/4) > 2 {
				t.Fatal("visible count", view, run.size, len(order[view])/4)
			}
			actual := make([]byte, len(pixels[view]))
			if err := r.ReadView(view, actual); err != nil {
				t.Fatal(err)
			}
			var delta, signal int
			for j, c := range actual {
				delta += absInt(int(c) - int(pixels[view][j]))
				if j%4 == 0 {
					signal += int(c)
				}
			}
			// GPU interpolation and fused dot products can exchange nearly
			// equal depths. Verify the order independently of the image.
			depth := make([]float32, n)
			for j := range p.Billboards {
				b := &p.Billboards[j]
				depth[b.PackedIndex] = p.Views[view].View.Mul4x1(b.Position.Vec4(1))[2]
			}
			seen := make([]bool, n)
			prev := float32(-math.MaxFloat32)
			for j := range len(order[view]) / 4 {
				index := binary.LittleEndian.Uint32(order[view][4*j:])
				if int(index) >= n || seen[index] || index%101 == 0 || depth[index]+.00001 < prev {
					t.Fatal("invalid or out-of-order index", view, j, index, prev)
				}
				prev = max(prev, depth[index])
				seen[index] = true
			}
			diff := 0
			for j := 0; j < min(int(run.size), len(order[view])/4); j++ {
				if binary.LittleEndian.Uint32(order[view][j*4:]) != binary.LittleEndian.Uint32(r.instData[at+j*4:]) {
					diff++
				}
			}
			at += int(run.size) * 4
			t.Logf("view %d visible %d/%d, changed ranks %d, mean absolute byte error %.6f", view, len(order[view])/4, run.size, diff, float64(delta)/float64(len(actual)))
			if signal < 1000 || delta > len(actual)/10 || turn == 0 && view == 0 && n < 10000 && diff != 0 {
				t.Fatal("sort disagreement", view, diff, signal, delta)
			}
		}
		r.splatSort.clouds[id] = size
	}
	for i := range p.Views {
		p.Views[i].View = mgl32.Translate3D(0, 0, 10)
	}
	p.Frame++
	s.finish()
	for i := range p.Views {
		var count [4]byte
		if err := reader.ReadBuffer(r.views[i].splatOrder.draw, 4, count[:]); err != nil || count != [4]byte{} {
			t.Fatal("stale visible count", count, err)
		}
	}
	p.Billboards = p.Billboards[:len(p.Billboards)-1]
	p.Frame++
	s.finish()
	if len(r.quadOrder) > 0 || len(r.quadRuns) != 0 {
		t.Fatal("subset replayed full texture")
	}
}
