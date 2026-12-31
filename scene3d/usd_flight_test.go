//go:build !js

package scene3d

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"testing"
)

type usdReference struct {
	name               string
	points, frames     int
	snapshot, duration float32
	check              func(*testing.T, *Object)
}

func TestUSDFerris(t *testing.T) {
	usdReference{"ferris", 21400, 12, 1, 8, func(t *testing.T, o *Object) {
		if o.deformable() {
			t.Fatal("rigid assembly has a deformer")
		}
	}}.verify(t)
}

func TestUSDOctopus(t *testing.T) {
	usdReference{"octopus", 14670, 16, 1, 2, func(t *testing.T, o *Object) {
		if o.Name == "Mantle" && len(o.Weights) != 18 {
			t.Fatalf("got %d targets want 18", len(o.Weights))
		}
	}}.verify(t)
}

func TestUSDPinwheels(t *testing.T) {
	usdReference{"pinwheels", 11502, 12, 1, 2, func(t *testing.T, o *Object) {
		if o.deformable() {
			t.Fatal("rigid assembly acquired a deformer")
		}
		if o.Name == "Sails" {
			want := Color{1, .048, .008, 1}
			x := o.world()[12]
			if x < -1 {
				want = Color{.008, .82, .64, 1}
			} else if x > 1 {
				want = Color{.021, .26, 1, 1}
			}
			if o.Material.Base != want {
				t.Fatalf("sail at %.2f has color %v, want %v", x, o.Material.Base, want)
			}
		}
	}}.verify(t)
}

func TestUSDFlight(t *testing.T) {
	usdReference{"flight", 3852, 10, 1.25, 2, func(t *testing.T, o *Object) {
		if o.skin == nil || len(o.skin.joints) != 8 {
			t.Fatalf("missing skin on %s", o.Name)
		}
		if o.Name == "Wings" && len(o.Weights) != 2 {
			t.Fatal("missing intermediate shape")
		}
	}}.verify(t)
}

func TestUSDSubdivisionKettle(t *testing.T) {
	usdReference{"kettle", 23384, 12, 1, 2, func(t *testing.T, o *Object) {
		if len(o.Weights) != 12 || len(o.Geometry.morphs) != 12 || o.skin != nil {
			t.Fatalf("bad refined motion on %s", o.Name)
		}
	}}.verify(t)
}

func TestUSDLanterns(t *testing.T) {
	usdReference{"lanterns", 9600, 12, 1, 2, func(t *testing.T, o *Object) {
		if o.skin != nil {
			if (o.Name == "dualQuaternion") != (o.skin.dual != nil) {
				t.Fatalf("incorrect skinning method on %s", o.Name)
			}
			if o.skin.dual != nil && (o.skin.prepareDual() == nil || o.skin.size() != 35) {
				t.Fatalf("palette size %d, GPU eligible %v", o.skin.size(), o.skin.prepareDual() != nil)
			}
		} else if o.Name != "dualQuaternion" || len(o.Geometry.morphs) != 96 {
			t.Fatalf("unexpected baked mesh %q with %d morphs", o.Name, len(o.Geometry.morphs))
		}
	}}.verify(t)
}

// Also measure halfway between every pair of exported keys. The
// independent OpenUSD oracle checks poses on the sampling grid.
func TestUSDLanternsInterpolation(t *testing.T) {
	var loader Loader
	defer loader.Close()
	result := <-loader.Load(t.Context(), "testdata/lanterns.usdz", "")
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	var buf bytes.Buffer
	if err := result.Model.WriteSceneGLB(&buf); err != nil {
		t.Fatal(err)
	}
	saved, err := DecodeGLB(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	lantern := func(root *Object) *Object {
		root.Mixer.Play(0)
		var leaf *Object
		root.Visit(func(o *Object) {
			if o.Geometry != nil && o.Name == "dualQuaternion" {
				leaf = o
			}
		})
		if leaf == nil {
			t.Fatal("missing lantern")
		}
		return leaf
	}
	source, target := lantern(result.Model), lantern(saved)
	var peak float32
	var count int
	for k := range 96 {
		time := (float32(k) + .5) / 48
		result.Model.Mixer.Seek(time)
		saved.Mixer.Seek(time)
		a, b := source.posed(), target.posed()
		for i := range uint32(len(a.vertices) / stride) {
			peak = max(peak, a.point(i).Sub(b.point(i)).Len())
			count++
		}
	}
	t.Logf("%d between-key positions, peak difference %.8g metres", count, peak)
	if !(peak < .002) {
		t.Fatal("excessive interpolation error")
	}
}

func TestUSDVertexCache(t *testing.T) {
	usdReference{"ray", 3457, 12, 1.625, 2, func(t *testing.T, o *Object) {
		if len(o.Weights) != 32 || len(o.Geometry.morphs) != 32 || o.skin != nil {
			t.Fatalf("invalid cache on %s", o.Name)
		}
		if o.Geometry.overflow(o.Weights) {
			t.Fatal("sparse frames should fit in GPU weights")
		}
	}}.verify(t)
}

func (r usdReference) verify(t *testing.T) {
	poses, err := os.ReadFile("testdata/" + r.name + ".poses")
	if err != nil {
		t.Fatal(err)
	}
	var loader Loader
	defer loader.Close()
	for _, ext := range []string{"usda", "usdc", "usdz"} {
		t.Run(ext, func(t *testing.T) {
			result := <-loader.Load(t.Context(), "testdata/"+r.name+"."+ext, "")
			if result.Err != nil {
				t.Fatal(result.Err)
			}
			root := result.Model
			r.compare(t, root, poses, false)
			if ext != "usdz" {
				return
			}
			root.Mixer.Seek(r.snapshot)
			for _, format := range []string{"glb", "usda", "usdz"} {
				t.Run(format+"-pose", func(t *testing.T) {
					var buf bytes.Buffer
					var err error
					if format == "glb" {
						err = root.WriteGLB(&buf)
					} else {
						err = loader.Export(root, format, &buf)
					}
					if err != nil {
						t.Fatal(err)
					}
					saved, err := loader.codec(format, nil).Decode(t.Context(), buf.Bytes())
					if err != nil {
						t.Fatal(err)
					}
					r.compare(t, saved, poses, true)
				})
			}
			for _, format := range []string{"glb", "gltf"} {
				t.Run(format, func(t *testing.T) {
					var buf bytes.Buffer
					if err := loader.Export(root, format, &buf); err != nil {
						t.Fatal(err)
					}
					saved, err := loader.codec(format, nil).Decode(t.Context(), buf.Bytes())
					if err != nil {
						t.Fatal(err)
					}
					r.compare(t, saved, poses, false)
				})
			}
		})
	}
}

func (r usdReference) compare(t *testing.T, root *Object, poses []byte, pose bool) {
	t.Helper()
	if pose {
		if root.Mixer != nil {
			t.Fatal("pose retained animation")
		}
	} else if root.Mixer == nil || len(root.Mixer.Clips()) != 1 || root.Mixer.Clips()[0].Duration != r.duration {
		t.Fatal("missing reference animation")
	}
	if !pose && !root.Mixer.Play(0) {
		t.Fatal("play failed")
	}
	src := bytes.NewReader(poses)
	read := func(dst any) {
		if err := binary.Read(src, binary.LittleEndian, dst); err != nil {
			t.Fatal(err)
		}
	}
	peak, total := float64(0), 0
	for src.Len() > 0 {
		var sec float32
		var parts uint32
		read(&sec)
		read(&parts)
		if pose && sec != r.snapshot {
			for range parts {
				var count uint32
				read(&count)
				if _, err := src.Seek(int64(count)*12, 1); err != nil {
					t.Fatal(err)
				}
			}
			continue
		}
		if !pose {
			root.Mixer.Seek(sec)
		}
		root.walk(root.parentMatrix(), true, func(d drawItem) {
			if parts == 0 {
				t.Fatal("extra part")
			}
			parts--
			o := d.object
			if pose && o.deformable() {
				t.Fatal("pose retained skin or shapes")
			}
			if !pose {
				r.check(t, o)
			}
			g := o.posed()
			var count uint32
			read(&count)
			if int(count) != len(g.vertices)/stride {
				t.Fatalf("%s expected %d points, got %d", o.Name, count, len(g.vertices)/stride)
			}
			for i := range count {
				var expected Vec3
				read(&expected)
				actual := d.transform.Mul4x1(g.point(i).Vec4(1)).Vec3()
				distance := float64(expected.Sub(actual).Len())
				if !(distance < .0001) {
					t.Fatalf("at %.5g %s #%d got %v want %v delta %.8g", sec, o.Name, i, actual, expected, distance)
				}
				peak = math.Max(peak, distance)
				total++
			}
		})
		if parts != 0 {
			t.Fatal("missing parts")
		}
	}
	if pose && total != r.points || !pose && total != r.points*r.frames {
		t.Fatal(total)
	}
	t.Logf("%d world positions, max distance %.8g metres", total, peak)
}
