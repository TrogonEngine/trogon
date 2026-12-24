package gfx

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
)

func puff(t testing.TB, bricks uint32, at float32) *VolumeData {
	t.Helper()
	d, err := NewVolumeData("puff", [3]uint32{bricks, bricks, bricks + 1}, mgl32.Vec3{-1, 0, 2}, mgl32.Vec3{1, 2, 5}, func(b [3]uint32, p *[VolumeBrickPoints]VolumePoint) bool {
		for i := range p {
			q := mgl32.Vec3{float32(b[0]*8 + uint32(i%9)), float32(b[1]*8 + uint32(i/9%9)), float32(b[2]*8 + uint32(i/81))}
			r := q.Sub(mgl32.Vec3{at, at, at}).Len() / float32(bricks*3)
			v := max(0, 1-r) * (1.2 + float32(math.Sin(float64(q[0]*.7+q[1]*.3))))
			p[i] = VolumePoint{Density: v, Temperature: v * 3, Emission: max(0, v-1)}
		}
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestVolumeClip(t *testing.T) {
	frames := []*VolumeData{puff(t, 3, 6), puff(t, 4, 14), puff(t, 2, 40)} // the last is empty
	for _, precision := range []int{16, 10, 6} {
		i := 0
		data, err := EncodeVolumeClip(12, precision, func() (*VolumeData, error) {
			if i == len(frames) {
				return nil, nil
			}
			i++
			return frames[i-1], nil
		})
		if err != nil {
			t.Fatal(err)
		}
		c, err := OpenVolumeClip(data)
		if err != nil {
			t.Fatal(err)
		}
		if c.Frames() != 3 || c.Rate() != 12 || c.Duration() != 250*time.Millisecond {
			t.Fatal(c.Frames(), c.Rate(), c.Duration())
		}
		var got *VolumeData
		for _, k := range []int{1, 0, 2, 1} { // into the memory of a larger one and back
			if got, err = c.Frame(k, got); err != nil {
				t.Fatal(err)
			}
			want := frames[k]
			if got.Bricks != want.Bricks || got.Min != want.Min || got.Max != want.Max || got.Density != want.Density || got.Validate() != nil || len(got.Points) != len(want.Points) {
				t.Fatalf("frame %d: %+v", k, got.Bricks)
			}
			if precision == 16 && !slices.Equal(got.Points, want.Points) {
				t.Fatal("points changed")
			}
			for i, v := range got.Points {
				w := want.Points[i]
				if off := int(v&0xffff) - int(w&0xffff); v>>16 != w>>16 || off*off > (65536>>precision)*(65536>>precision) {
					t.Fatalf("%d bits: point %d is %x, was %x", precision, i, v, w)
				}
			}
		}
		if _, err := c.Frame(3, nil); err == nil {
			t.Fatal("a frame past the end")
		}
	}
}

// Damage gives an error or another picture, never a crash or much memory.
func TestVolumeClipDamaged(t *testing.T) {
	d, done := puff(t, 3, 8), false
	data, err := EncodeVolumeClip(24, 8, func() (*VolumeData, error) {
		if done {
			return nil, nil
		}
		done = true
		return d, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	rnd := rand.New(rand.NewPCG(1, 2))
	failed := 0
	for i := range 3000 {
		bad := slices.Clone(data)
		if i%3 == 0 {
			bad = bad[:rnd.IntN(len(bad))]
		} else {
			for range 1 + rnd.IntN(3) {
				at := rnd.IntN(len(bad))
				if i%3 == 1 {
					at = rnd.IntN(90) // the headers
				}
				bad[at] = byte(rnd.Uint32())
			}
		}
		c, err := OpenVolumeClip(bad)
		if err == nil {
			var f *VolumeData
			if f, err = c.Frame(0, nil); err == nil {
				if err := f.Validate(); err != nil {
					t.Fatal(err)
				}
			}
		}
		if err != nil {
			failed++
		}
	}
	if failed < 2000 {
		t.Fatal("damage went unseen", failed)
	}
}

func BenchmarkVolumeClipFrame(b *testing.B) {
	d, done := puff(b, 12, 45), false
	data, err := EncodeVolumeClip(24, 10, func() (*VolumeData, error) {
		if done {
			return nil, nil
		}
		done = true
		return d, nil
	})
	if err != nil {
		b.Fatal(err)
	}
	c, err := OpenVolumeClip(data)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportMetric(float64(len(data))/float64(4*len(d.Points)), "ratio")
	b.SetBytes(int64(4 * len(d.Points)))
	var f *VolumeData
	for b.Loop() {
		if f, err = c.Frame(0, f); err != nil {
			b.Fatal(err)
		}
	}
}
