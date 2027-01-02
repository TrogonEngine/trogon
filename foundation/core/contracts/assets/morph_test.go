package assets_test

import (
	"encoding/binary"
	"errors"
	"math"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// morphMesh is a strip of n vertices with a target that lifts every third
// one, one that only turns normals, and one that moves nothing.
func morphMesh(t testing.TB, n int) *assets.Mesh {
	t.Helper()
	m := testMesh()
	m.VertexCount = uint32(n)
	m.Vertices = make([]byte, n*int(m.Layout.Stride()))
	if n > 1<<16 {
		m.IndexFormat, m.Indices = assets.Index32, make([]byte, 12)
	}
	lift, turn := make([][3]float32, n), make([][3]float32, n)
	for i := range n {
		if i%3 == 0 {
			lift[i] = [3]float32{0, float32(i+1) / float32(n), -0.25}
		}
		turn[i] = [3]float32{1, 0, -1}
	}
	for _, s := range []struct {
		name           string
		weight         float32
		pos, nrm, tang [][3]float32
	}{{"lift", 0.5, lift, turn, nil}, {"turn", 0, nil, turn, turn}, {"still", 0, nil, nil, nil}} {
		mt, err := assets.NewMorphTarget(s.name, s.weight, s.pos, s.nrm, s.tang)
		if err != nil {
			t.Fatal(err)
		}
		m.Morphs = append(m.Morphs, mt)
	}
	return m
}

func morphModel() *assets.Model {
	m := testModel()
	m.Nodes[1].Morphs = []assets.NodeMorph{{Name: "smile", Weight: 0.25}, {Name: "blink"}}
	m.Animations = []assets.Animation{
		{Name: "wink", Duration: 60, Morphs: []assets.MorphTrack{
			{Node: 1, Target: 1, Keys: []assets.MorphKey{{Tick: 0, Weight: 0}, {Tick: 30, Weight: 1}, {Tick: 60, Weight: 0}}},
			{Node: 1, Target: 0, Step: true, Keys: []assets.MorphKey{{Tick: 0.5, Weight: -1}}}}},
		{Name: "nod", Duration: 10, Channels: []assets.Channel{{Node: 1, Keys: []assets.Keyframe{{}}}}},
	}
	return m
}

func TestMorphsRoundTrip(t *testing.T) {
	for _, a := range []assets.Asset{morphMesh(t, 10), morphMesh(t, 1<<16), morphMesh(t, 1<<16+1), morphModel()} {
		g := assets.NewGUID()
		b, err := assets.Encode(g, a)
		if err != nil {
			t.Fatal(err)
		}
		_, got, err := assets.Decode(b, lim)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, a) {
			t.Errorf("%s: decoded differs", a.Kind())
		}
		if again, _ := assets.Encode(g, got); string(again) != string(b) {
			t.Errorf("%s: re-encoding changed the bytes", a.Kind())
		}
	}
}

// An asset without targets is stored exactly as before there were any.
func TestNoMorphsNoChunk(t *testing.T) {
	for _, a := range []assets.Asset{testMesh(), testModel()} {
		b, _ := assets.Encode(assets.NewGUID(), a)
		c, err := assets.DecodeContainer(b, lim)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := c.Chunk(assets.ChunkMorphs); ok {
			t.Errorf("%s: a morph chunk without targets", a.Kind())
		}
	}
}

// Every component is within scale/65534 of its source, vertices that do not
// move are not stored, and quantising the result again changes nothing.
func TestMorphErrorBound(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for _, size := range []float64{1e-30, 1e-3, 1, 250, 1e30} {
		src := [3][][3]float32{}
		for a := range src {
			src[a] = make([][3]float32, 500)
			for v := range src[a] {
				if v%4 == 0 {
					continue
				}
				for j := range 3 {
					src[a][v][j] = float32((r.Float64()*2 - 1) * size * math.Pow(10, -6*r.Float64()))
				}
			}
		}
		mt, err := assets.NewMorphTarget("x", 1, src[0], src[1], src[2])
		if err != nil {
			t.Fatal(err)
		}
		if len(mt.Vertices) != 375 {
			t.Errorf("size %g: %d of 375 moving vertices", size, len(mt.Vertices))
		}
		var back [3][][3]float32
		for a, d := range []assets.MorphDeltas{mt.Position, mt.Normal, mt.Tangent} {
			back[a] = make([][3]float32, 500)
			for i, v := range mt.Vertices {
				back[a][v] = d.At(i)
			}
			// Half a step, and a rounding of the result to float32.
			bound := float64(d.Scale) / 65534 * (1 + 1e-3)
			for v := range back[a] {
				for j := range 3 {
					if e := math.Abs(float64(back[a][v][j]) - float64(src[a][v][j])); e > bound {
						t.Fatalf("size %g, attribute %d, vertex %d: error %g over %g", size, a, v, e, bound)
					}
				}
			}
		}
		again, err := assets.NewMorphTarget("x", 1, back[0], back[1], back[2])
		if err != nil || !reflect.DeepEqual(again, mt) {
			t.Errorf("size %g: quantising twice differs (%v)", size, err)
		}
	}
}

func TestNewMorphTargetRejects(t *testing.T) {
	nan, inf := float32(math.NaN()), float32(math.Inf(1))
	one := [][3]float32{{1, 0, 0}}
	for name, f := range map[string]func() error{
		"NaN weight": func() error { _, err := assets.NewMorphTarget("jaw", nan, one, nil, nil); return err },
		"NaN delta": func() error {
			_, err := assets.NewMorphTarget("jaw", 0, [][3]float32{{0, nan, 0}}, nil, nil)
			return err
		},
		"Inf normal": func() error {
			_, err := assets.NewMorphTarget("jaw", 0, one, [][3]float32{{inf, 0, 0}}, nil)
			return err
		},
		"lengths": func() error { _, err := assets.NewMorphTarget("jaw", 0, one, make([][3]float32, 2), nil); return err },
	} {
		if err := f(); !errors.Is(err, assets.ErrCorrupt) || !strings.Contains(err.Error(), `"jaw"`) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestMorphValidation(t *testing.T) {
	inf := float32(math.Inf(1))
	small := lim
	small.MaxMorphTargets, small.MaxMorphDeltas = 3, 13
	mesh := map[string]func(*assets.Mesh){
		"no name":           func(m *assets.Mesh) { m.Morphs[1].Name = "" },
		"name is used":      func(m *assets.Mesh) { m.Morphs[1].Name = "lift" },
		"weight":            func(m *assets.Mesh) { m.Morphs[1].Weight = inf },
		"vertex 10 of 10":   func(m *assets.Mesh) { m.Morphs[1].Vertices[9] = 10 },
		"out of range or":   func(m *assets.Mesh) { m.Morphs[1].Vertices[1] = 0 },
		"3 normal deltas":   func(m *assets.Mesh) { m.Morphs[1].Normal.Q = m.Morphs[1].Normal.Q[:3] },
		"tangent scale +In": func(m *assets.Mesh) { m.Morphs[1].Tangent.Scale = inf },
		"position scale 1":  func(m *assets.Mesh) { m.Morphs[1].Position.Scale = 1 },
		"normal scale -1":   func(m *assets.Mesh) { m.Morphs[1].Normal.Scale = -1 },
		"normal delta 2":    func(m *assets.Mesh) { m.Morphs[1].Normal.Q[2][1] = -32768 },
		"4 morph targets":   func(m *assets.Mesh) { m.Morphs = append(m.Morphs, assets.MorphTarget{Name: "x"}) },
		"morph deltas":      func(m *assets.Mesh) { small.MaxMorphDeltas = 12 },
	}
	for want, damage := range mesh {
		m := morphMesh(t, 10)
		// "lift" moves every vertex too: its normals turn.
		small.MaxMorphDeltas = 20
		if err := m.Validate(small); err != nil {
			t.Fatal(err)
		}
		damage(m)
		err := m.Validate(small)
		if err == nil || !strings.Contains(err.Error(), want) || !errors.Is(err, assets.ErrCorrupt) && !errors.Is(err, assets.ErrLimit) {
			t.Errorf("%s: %v", want, err)
		}
		// The decoder refuses it too; a count that does not match its
		// vertices cannot even be read.
		if _, _, err := assets.DecodeMesh(assets.EncodeMesh(assets.NewGUID(), m), small); err == nil {
			t.Errorf("%s: decoded", want)
		}
	}
	model := map[string]func(*assets.Model){
		"morph target 1":        func(m *assets.Model) { m.Nodes[1].Morphs[1].Name = "smile" },
		"morph target 0 \"\"":   func(m *assets.Model) { m.Nodes[1].Morphs[0].Name = "" },
		"morph target 0":        func(m *assets.Model) { m.Nodes[1].Morphs[0].Weight = inf },
		"node 1: invalid":       func(m *assets.Model) { m.Nodes[1].Mesh = assets.GUID{} },
		"target 2) names no":    func(m *assets.Model) { m.Animations[0].Morphs[0].Target = 2 },
		"(node 7, target":       func(m *assets.Model) { m.Animations[0].Morphs[0].Node = 7 },
		"track 1 (node 1":       func(m *assets.Model) { m.Animations[0].Morphs[1].Target = 1 },
		"has no keys":           func(m *assets.Model) { m.Animations[0].Morphs[0].Keys = nil },
		"key 1 at tick 0":       func(m *assets.Model) { m.Animations[0].Morphs[0].Keys[1].Tick = 0 },
		"key 2 at tick 61":      func(m *assets.Model) { m.Animations[0].Morphs[0].Keys[2].Tick = 61 },
		"tick 30 with weight +": func(m *assets.Model) { m.Animations[0].Morphs[0].Keys[1].Weight = inf },
		"invalid animation":     func(m *assets.Model) { m.Animations[0].Morphs = nil },
	}
	for want, damage := range model {
		m := morphModel()
		if err := m.Validate(); err != nil {
			t.Fatal(err)
		}
		damage(m)
		if err := m.Validate(); !errors.Is(err, assets.ErrCorrupt) || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
		if _, _, err := assets.DecodeModel(assets.EncodeModel(assets.NewGUID(), m), lim); err == nil {
			t.Errorf("%s: decoded", want)
		}
	}
}

// rechunk replaces an asset's morph chunk, with valid checksums.
func rechunk(t testing.TB, a assets.Asset, chunk []byte) []byte {
	t.Helper()
	b, err := assets.Encode(assets.NewGUID(), a)
	if err != nil {
		t.Fatal(err)
	}
	c, err := assets.DecodeContainer(b, lim)
	if err != nil {
		t.Fatal(err)
	}
	out := &assets.Container{Kind: c.Kind, FormatVersion: c.FormatVersion, GUID: c.GUID}
	for _, ch := range c.Chunks {
		if ch.Tag == assets.ChunkMorphs {
			ch.Data = chunk
		}
		out.Add(ch.Tag, ch.Data)
	}
	return out.Encode()
}

func morphChunk(t testing.TB, a assets.Asset) []byte {
	t.Helper()
	b, _ := assets.Encode(assets.NewGUID(), a)
	c, err := assets.DecodeContainer(b, lim)
	if err != nil {
		t.Fatal(err)
	}
	p, err := c.MustChunk(assets.ChunkMorphs)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// A cut or padded chunk is refused at every length.
func TestMorphChunkTruncation(t *testing.T) {
	for _, a := range []assets.Asset{morphMesh(t, 4), morphModel()} {
		p := morphChunk(t, a)
		for n := range len(p) {
			if _, _, err := assets.Decode(rechunk(t, a, p[:n]), lim); !errors.Is(err, assets.ErrCorrupt) {
				t.Fatalf("%s: %d of %d bytes: %v", a.Kind(), n, len(p), err)
			}
		}
		if _, _, err := assets.Decode(rechunk(t, a, append(p[:len(p):len(p)], 0)), lim); !errors.Is(err, assets.ErrCorrupt) {
			t.Errorf("%s: a trailing byte: %v", a.Kind(), err)
		}
		huge := binary.LittleEndian.AppendUint32(nil, math.MaxUint32)
		if _, _, err := assets.Decode(rechunk(t, a, huge), lim); err == nil {
			t.Errorf("%s: four billion entries accepted", a.Kind())
		}
	}
}

// FuzzMorphs feeds arbitrary morph chunks, with valid checksums around them,
// to the decoders: what they accept is valid, converts for the renderer and
// encodes to the same asset again.
func FuzzMorphs(f *testing.F) {
	f.Add(false, morphChunk(f, morphMesh(f, 10)))
	f.Add(true, morphChunk(f, morphModel()))
	f.Fuzz(func(t *testing.T, model bool, chunk []byte) {
		if model {
			_, m, err := assets.DecodeModel(rechunk(t, morphModel(), chunk), lim)
			if err != nil {
				return
			}
			_, again, err := assets.DecodeModel(assets.EncodeModel(assets.NewGUID(), m), lim)
			if err != nil || len(again.Animations[0].Morphs) != len(m.Animations[0].Morphs) {
				t.Fatalf("an accepted model does not survive encoding: %v", err)
			}
			return
		}
		_, m, err := assets.DecodeMesh(rechunk(t, morphMesh(t, 10), chunk), lim)
		if err != nil {
			return
		}
		d, err := m.MeshData()
		if err != nil || len(d.Morphs) != len(m.Morphs) {
			t.Fatalf("%d targets convert to %d: %v", len(m.Morphs), len(d.Morphs), err)
		}
		for i, g := range d.Morphs {
			for _, v := range g.Vertices {
				if v >= m.VertexCount {
					t.Fatalf("target %d moves vertex %d", i, v)
				}
			}
			for _, p := range g.Position {
				for _, x := range p {
					if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) {
						t.Fatalf("target %d moves by %v", i, p)
					}
				}
			}
		}
		if _, again, err := assets.DecodeMesh(assets.EncodeMesh(assets.NewGUID(), m), lim); err != nil || !reflect.DeepEqual(again.Morphs, m.Morphs) {
			t.Fatalf("an accepted mesh does not survive encoding: %v", err)
		}
	})
}

func TestMorphsReachTheRenderer(t *testing.T) {
	m := morphMesh(t, 10)
	if m.MorphIndex("turn") != 1 || m.MorphIndex("jaw") != -1 {
		t.Errorf("turn is %d, jaw is %d", m.MorphIndex("turn"), m.MorphIndex("jaw"))
	}
	if got, want := m.GPUBytes()-testMeshBytes(m), int64(6*(10+10+10+10)); got != want {
		t.Errorf("the targets cost %d bytes, want %d", got, want)
	}
	d, err := m.MeshData()
	if err != nil {
		t.Fatal(err)
	}
	lift := d.Morphs[0]
	if len(lift.Vertices) != 10 || len(lift.Normal) != 10 || lift.Tangent != nil {
		t.Fatalf("%+v", lift)
	}
	if p := lift.Position[9]; math.Abs(float64(p[1])-1) > 1e-6 || math.Abs(float64(p[2])+0.25) > 2e-5 || lift.Position[1] != ([3]float32{}) {
		t.Errorf("vertex 9 moves by %v, vertex 1 by %v", p, lift.Position[1])
	}
	if len(d.Morphs[2].Vertices) != 0 {
		t.Errorf("the still target moves %v", d.Morphs[2].Vertices)
	}
}

func testMeshBytes(m *assets.Mesh) int64 { return int64(len(m.Vertices) + len(m.Indices)) }

func BenchmarkDecodeMorphs(b *testing.B) {
	m := testMesh()
	const n = 20_000
	m.VertexCount, m.Vertices = n, make([]byte, n*int(m.Layout.Stride()))
	d := make([][3]float32, n)
	for i := range 4000 {
		d[5*i] = [3]float32{1, float32(i), 2}
	}
	for i := range 52 {
		t, err := assets.NewMorphTarget(string(rune('A'+i)), 0, d, d, nil)
		if err != nil {
			b.Fatal(err)
		}
		m.Morphs = append(m.Morphs, t)
	}
	data := assets.EncodeMesh(assets.NewGUID(), m)
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	for b.Loop() {
		if _, _, err := assets.DecodeMesh(data, lim); err != nil {
			b.Fatal(err)
		}
	}
}
