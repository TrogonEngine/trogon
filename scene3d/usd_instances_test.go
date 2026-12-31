//go:build !js

package scene3d

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"testing"
)

func TestUSDPointInstancer(t *testing.T) {
	poses, err := os.ReadFile("testdata/bloom.poses")
	if err != nil {
		t.Fatal(err)
	}
	var loader Loader
	defer loader.Close()
	for _, format := range []string{"usda", "usdc", "usdz"} {
		t.Run(format, func(t *testing.T) {
			result := <-loader.Load(t.Context(), "testdata/bloom."+format, "")
			if result.Err != nil {
				t.Fatal(result.Err)
			}
			o := result.Model
			geometries := map[*Geometry]bool{}
			materials := map[*Material]bool{}
			o.Visit(func(n *Object) {
				if n.Geometry != nil {
					geometries[n.Geometry] = true
					materials[n.Material] = true
				}
			})
			if len(geometries) != 2 || len(materials) != 10 {
				t.Fatalf("geometry %d, materials %d", len(geometries), len(materials))
			}
			verifyBloom(t, o, poses)
			if format != "usdz" {
				return
			}
			o.Mixer.Seek(1)
			for _, ext := range []string{"glb", "gltf", "usda", "usdz"} {
				t.Run(ext, func(t *testing.T) {
					var buf bytes.Buffer
					if err := loader.Export(o, ext, &buf); err != nil {
						t.Fatal(err)
					}
					back, err := loader.codec(ext, nil).Decode(t.Context(), buf.Bytes())
					if err != nil {
						t.Fatal(err)
					}
					if ext == "glb" || ext == "gltf" {
						verifyBloom(t, back, poses)
						return
					}
					var count int
					back.walk(back.parentMatrix(), true, func(d drawItem) { count++ })
					if count != 190 {
						t.Fatalf("wrong pose export count: %d", count)
					}
				})
			}
		})
	}
}

func verifyBloom(t *testing.T, o *Object, poses []byte) {
	t.Helper()
	if o.Mixer == nil || len(o.Mixer.Clips()) != 1 || o.Mixer.Clips()[0].Duration != 2 {
		t.Fatal("missing two second timeline")
	}
	var rest int
	o.walk(o.parentMatrix(), true, func(drawItem) { rest++ })
	if rest != 188 {
		t.Fatalf("before playback got %d visible copies, want 188", rest)
	}
	o.Mixer.Play(0)
	src := bytes.NewReader(poses)
	read := func(v any) {
		if err := binary.Read(src, binary.LittleEndian, v); err != nil {
			t.Fatal(err)
		}
	}
	var total int
	var peak float64
	for src.Len() > 0 {
		var seconds float32
		var count uint32
		read(&seconds)
		read(&count)
		o.Mixer.Seek(seconds)
		var found int
		o.walk(o.parentMatrix(), true, func(d drawItem) {
			if found >= int(count) {
				t.Fatalf("extra instance at %g seconds", seconds)
			}
			var row, proto uint32
			var m Mat4
			read(&row)
			read(&proto)
			read(&m)
			if name := [2]string{"Petal", "Bud"}[proto]; d.object.Name != name {
				t.Fatalf("at %g row %d got %s, want %s", seconds, row, d.object.Name, name)
			}
			for i, v := range m {
				delta := math.Abs(float64(d.transform[i] - v))
				peak = max(peak, delta)
				if !(delta <= .0001) {
					t.Fatalf("at %g row %d element %d: got %g want %g (delta %g)", seconds, row, i, d.transform[i], v, delta)
				}
			}
			found++
		})
		if found != int(count) {
			t.Fatalf("at %g got %d expected %d", seconds, found, count)
		}
		total += found
	}
	if total != 1317 {
		t.Fatalf("expected 1317 poses, got %d", total)
	}
	t.Logf("%d OpenUSD world matrices, max absolute error %.8g", total, peak)
}
