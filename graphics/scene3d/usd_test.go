//go:build !js

package scene3d

import (
	"archive/zip"
	"bytes"
	"math"
	"testing"
)

func TestUSDFormats(t *testing.T) {
	var loader Loader
	defer loader.Close()
	for _, format := range []string{"usda", "usdc", "usdz"} {
		t.Run(format, func(t *testing.T) {
			result := <-loader.Load(t.Context(), "testdata/orrery."+format, "")
			if result.Err != nil {
				t.Fatal(result.Err)
			}
			o := result.Model
			if o.Mixer == nil || len(o.Mixer.Clips()) != 1 || o.Mixer.Clips()[0].Duration != 4 {
				t.Fatal("missing timeline")
			}
			var meshes, triangles, images, lights int
			var arm *Object
			o.Visit(func(n *Object) {
				if n.Geometry != nil {
					meshes++
					triangles += n.Geometry.Triangles()
					if n.Material.BaseMap != nil {
						images++
						if tx := n.Material.Transforms[0]; tx == nil || tx.Scale[0] != 16 {
							t.Fatal("lost texture repeat")
						}
					}
				}
				if n.Name == "Arm0" {
					arm = n
				}
				if n.Punctual != nil {
					lights++
				}
			})
			if meshes != 14 || triangles != 7808 || images != 1 || lights != 1 || len(o.Cameras()) != 1 || arm == nil {
				t.Fatalf("meshes %d triangles %d images %d lights %d cameras %d", meshes, triangles, images, lights, len(o.Cameras()))
			}
			t.Log("triangles", triangles)
			o.Mixer.Play(0)
			for _, sec := range []float32{0, .5, 1, 2, 3, 4} {
				o.Mixer.Seek(sec)
				x := arm.world().Mul4x1(Vec4{74, 0, 0, 1})[0]
				if math.Abs(float64(x)-.74*math.Cos(1.5*math.Pi*float64(sec))) > 1e-4 {
					t.Fatalf("bad planet position at %g s: %g", sec, x)
				}
			}
			if format != "usdz" {
				return
			}
			o.Mixer.Seek(1)
			lo, hi, _ := o.Bounds()
			for _, ext := range []string{"usda", "usdz", "glb"} {
				var buf bytes.Buffer
				if err := loader.Export(o, ext, &buf); err != nil {
					t.Fatal(err)
				}
				if ext == "usdz" {
					z, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
					if err != nil || len(z.File) != 2 {
						t.Fatal("missing USDZ texture", err)
					}
					for _, f := range z.File {
						offset, err := f.DataOffset()
						if err != nil || offset%64 != 0 || f.Method != zip.Store || f.Flags&9 != 0 {
							t.Fatal("invalid package entry", f.Name, offset)
						}
					}
				}
				back, err := loader.codec(ext, nil).Decode(t.Context(), buf.Bytes())
				if err != nil {
					t.Fatal(ext, err)
				}
				if ext == "glb" {
					if back.Mixer == nil {
						t.Fatal("lost timeline")
					}
					back.Mixer.Play(0)
					back.Mixer.Seek(1)
				}
				a, b, ok := back.Bounds()
				if !ok || a.Sub(lo).Len()+b.Sub(hi).Len() > .0001 {
					t.Fatalf("%s bounds %v..%v expected %v..%v", ext, a, b, lo, hi)
				}
			}
		})
	}
}
