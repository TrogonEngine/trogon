package geometrypages

import (
	"bytes"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"math"
	"testing"
	"time"
)

func TestPackedTransitions(t *testing.T) {
	m := grid(16)
	for i := 0; i < len(m.Vertices); i += 12 {
		v := m.Vertices[i:]
		v[2] += float32(.23 * math.Sin(4*float64(v[0])) * math.Cos(3*float64(v[1])))
		v[3], v[5], v[8], v[10] = .6, .8, .8, -.6
	}
	h, err := Partition(m, 8192, nil)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err = Bake(&buf, m, 8192); err != nil {
		t.Fatal(err)
	}
	a, err := OpenArchive(bytes.NewReader(buf.Bytes()), int64(buf.Len()), nil)
	if err != nil {
		t.Fatal(err)
	}
	positions := map[[2]float32]mgl32.Vec3{}
	original, children, shared := 0, 0, 0
	var worst float32
	for i, p := range a.Pages {
		raw, _ := h.Load(i)
		original += 4 * (len(raw.Vertices) + len(raw.Indices) + 1)
		part, err := a.smooth(i)
		if err != nil {
			t.Fatal(err)
		}
		parent := map[mgl32.Vec3]bool{}
		if p.Parent >= 0 {
			coarse, err := a.Load(p.Parent)
			if err != nil {
				t.Fatal(err)
			}
			for j := 0; j < len(coarse.Vertices); j += 12 {
				parent[mgl32.Vec3(coarse.Vertices[j:j+3])] = true
			}
		}
		delta := map[uint32]mgl32.Vec3{}
		for _, target := range part.Morphs {
			for j, k := range target.Vertices {
				delta[k] = target.Position[j]
				children++
			}
		}
		for j := 0; j < len(part.Vertices); j += 12 {
			v := part.Vertices[j : j+12]
			point := mgl32.Vec3(v[:3])
			key := [2]float32(v[6:8])
			if last, ok := positions[key]; ok {
				if last != point {
					t.Fatal("cracked shared point", point, last)
				}
				shared++
			}
			positions[key] = point
			for k := 3; k < 12; k++ {
				if math.Abs(float64(v[k]-raw.Vertices[j+k])) > 1.6e-5 {
					t.Fatal("tangent or uv", v)
				}
			}
			worst = max(worst, point.Sub(mgl32.Vec3(raw.Vertices[j:j+3])).Len())
			d := delta[uint32(j/12)]
			if (key[0] == 0 || key[0] == 1 || key[1] == 0 || key[1] == 1) && d != (mgl32.Vec3{}) {
				t.Fatal("moved boundary", v)
			}
			if p.Parent >= 0 {
				found := false
				for vertex := range parent {
					if vertex.Sub(point.Add(d)).Len() < 1e-6 {
						found = true
						break
					}
				}
				if !found {
					t.Fatal("wrong parent surface", point, d)
				}
			}
		}
	}
	payload := buf.Len() - archiveHeader - len(a.Pages)*entryBytes
	t.Logf("payload %d / %d, moved %d, shared %d, max displacement %.8f", payload, original, children, shared, worst)
	if children == 0 || shared == 0 || payload*10 > original*7 || worst > .00005 {
		t.Fatal("page packing")
	}
	c := a.Config(len(a.Pages), .01, 0)
	c.TransitionFrames = 4
	s := start(t, device(t, null.New(null.Config{})), c)
	deadline := time.Now().Add(10 * time.Second)
	for frame := 0; frame < 9; {
		packet := camera(0, 0)
		st, err := s.Append(packet, 1<<20)
		if err != nil {
			t.Fatal(err)
		}
		if st.Transitioning && len(packet.Morphs) == 0 && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
			continue
		}
		if st.Transitioning != (frame < 8) {
			t.Fatal(frame, st)
		}
		if frame < 8 && len(packet.Morphs) == 0 {
			t.Fatal("no transition", frame)
		}
		frame++
		for _, w := range packet.Morphs {
			if w.Weight != 1-float32((frame-1)%4)/4 {
				t.Fatal(frame, w)
			}
		}
	}
}

func TestWidePageIndices(t *testing.T) {
	m := &gfx.MeshData{Vertices: make([]float32, 6*65537), Indices: []uint32{0, 65536, 42}}
	var grid lattice
	raw := grid.encode(nil, m, nil)
	clear(m.Indices)
	if _, _, ok := grid.decode(raw, m, false); !ok || m.Indices[1] != 65536 || len(raw) != packedSize(m.Format, 65537, 3)+4 {
		t.Fatal("wide index", m.Indices)
	}
}
