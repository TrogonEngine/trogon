//go:build !js

package scene3d

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestFBXRoundTrip(t *testing.T) {
	if !hasDecoder() {
		t.Skip("needs Node.js")
	}
	var loader Loader
	defer loader.Close()
	result := <-loader.Load(t.Context(), "testdata/koi.fbx", "")
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	data, err := os.ReadFile("testdata/koi.json")
	if err != nil {
		t.Fatal(err)
	}
	var frames []struct {
		Time   float32
		Points []Vec3
	}
	if err = json.Unmarshal(data, &frames); err != nil || len(frames) != 6 {
		t.Fatalf("reference poses %d: %v", len(frames), err)
	}

	check := func(root *Object) {
		t.Helper()
		mix := root.Mixer
		if mix == nil || len(mix.Clips()) != 1 || mix.Clips()[0] != (Clip{"Swim", 2}) || !mix.Play(0) {
			t.Fatal("lost FBX animation")
		}
		cameras := root.Cameras()
		if len(cameras) != 1 || cameras[0].Lens.Name != "Reef" {
			t.Fatal("lost FBX camera")
		}
		pos, dir, _ := cameras[0].axes()
		if pos.Sub(Vec3{-2.35, 1.9, 5.12}).Len() > .0001 || dir.Dot((Vec3{0, .05, 0}).Sub(pos).Normalize()) < .99999 {
			t.Fatalf("camera moved: %v %v", pos, dir)
		}
		var parts []*Object
		var lights, images, rigid, triangles int
		root.Visit(func(o *Object) {
			if o.Punctual != nil && o.Punctual.Kind == PunctualDirectional {
				lights++
			}
			if o.Geometry == nil {
				return
			}
			triangles += o.Geometry.Triangles()
			if o.skin == nil {
				rigid++
				return
			}
			if len(o.skin.joints) != 2 || len(o.Weights) != 1 {
				t.Fatal("lost skin or morph target")
			}
			if im := o.Material.BaseMap; im != nil && im.Rect.Dx() == 128 && im.Rect.Dy() == 64 {
				images++
			}
			parts = append(parts, o)
		})
		if len(parts) != 2 || images != 1 || lights != 1 || rigid != 6 || triangles != 2144 {
			t.Fatalf("got %d skinned parts, %d images, %d lights, %d rigid meshes, %d triangles", len(parts), images, lights, rigid, triangles)
		}
		// Match each reference point to a fixed face corner at rest, then
		// follow that same vertex throughout the entire clip.
		type vertex struct {
			part  int
			index uint32
		}
		var vertices []vertex
		var maxError float32
		for fi, f := range frames {
			mix.Seek(f.Time)
			var posed []*Geometry
			for _, p := range parts {
				posed = append(posed, p.posed())
			}
			world := func(v vertex) Vec3 { return parts[v.part].world().Mul4x1(posed[v.part].point(v.index).Vec4(1)).Vec3() }
			if len(f.Points) != 7 {
				t.Fatal("missing Blender samples")
			}
			for i, want := range f.Points {
				if fi == 0 {
					minDist := float32(1e30)
					var best vertex
					for p, g := range posed {
						for _, j := range g.indices {
							v := vertex{p, j}
							if d := world(v).Sub(want).Len(); d < minDist {
								best = v
								minDist = d
							}
						}
					}
					vertices = append(vertices, best)
				}
				got := world(vertices[i])
				delta := got.Sub(want).Len()
				maxError = max(maxError, delta)
				if !finite(delta) || delta > 1e-4 {
					t.Fatalf("t=%g vertex=%d got %v want %v error %g", f.Time, i, got, want, delta)
				}
			}
		}
		t.Logf("42 animated vertex positions, max error %.8g m", maxError)
	}
	check(result.Model)
	result.Model.Mixer.Seek(.5)
	var glb bytes.Buffer
	if err := loader.Export(result.Model, "glb", &glb); err != nil {
		t.Fatal(err)
	}
	saved, err := DecodeGLB(glb.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	check(saved)
	if err := loader.Export(result.Model, "fbx", &glb); err == nil {
		t.Fatal("FBX is import only")
	}
}

func TestFBXFailure(t *testing.T) {
	if modelFormat("ship.FBX?rev=2#scene") != "fbx" {
		t.Fatal("format detection")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := DecodeFBX(ctx, nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if !hasDecoder() {
		t.Skip("needs Node.js")
	}
	if obj, err := DecodeFBX(t.Context(), []byte(strings.Repeat("not a model ", 30)), nil); err == nil || obj != nil {
		t.Fatal("accepted malformed FBX")
	}
}

func TestASCIIBackdropFBX(t *testing.T) {
	if !hasDecoder() {
		t.Skip("needs Node.js")
	}
	var l Loader
	defer l.Close()
	result := <-l.Load(t.Context(), "testdata/panel.fbx", "")
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	progress := l.Progress()
	model, err := os.ReadFile("testdata/panel.fbx")
	if err != nil {
		t.Fatal(err)
	}
	image, err := os.ReadFile("testdata/maps/glaze tile.png")
	if err != nil {
		t.Fatal(err)
	}
	if progress.Bytes != int64(len(model)+len(image)) || progress.TotalBytes != progress.Bytes || progress.Unknown != 0 {
		t.Fatal(progress)
	}
	lo, hi, ok := result.Model.Bounds()
	if !ok || lo.Sub(Vec3{-2.2, 0, 0}).Len() > 1e-5 || hi.Sub(Vec3{2.2, 1, 0}).Len() > 1e-5 {
		t.Fatalf("expected metres, got %v to %v", lo, hi)
	}
	var parts []*Object
	result.Model.Visit(func(o *Object) {
		if o.Geometry != nil {
			parts = append(parts, o)
		}
	})
	if len(parts) != 2 || parts[0].Geometry != parts[1].Geometry || parts[0].Material != parts[1].Material {
		t.Fatal("expected two instances")
	}
	g := parts[0].Geometry
	if im := parts[0].Material.BaseMap; im == nil || im.Rect.Dx() != 32 || g.Triangles() != 2 || len(g.colors) != 4 {
		t.Fatal("incomplete ASCII mesh")
	}
	for i, c := range g.colors {
		v := g.vertices[i*stride:]
		if v[0] == -1 && v[1] == 0 {
			if c != [4]float32{1, 0, 0, 1} || v[6] != 0 || v[7] != 1 {
				t.Fatalf("incorrect color or UV %v %v", c, v[6:8])
			}
			return
		}
	}
	t.Fatal("missing bottom left corner")
}

func TestFBXResourcePaths(t *testing.T) {
	if !hasDecoder() {
		t.Skip("needs Node.js")
	}
	file, err := os.ReadFile("testdata/panel.fbx")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = DecodeFBX(t.Context(), file, nil); err == nil {
		t.Fatal("missing resource accepted")
	}
	for _, name := range []string{"../tile.png", "/tmp/tile.png", "C:\\tile.png", "https://example.org/tile.png"} {
		input := bytes.Replace(file, []byte("maps\\glaze tile.png"), []byte(name), 1)
		if _, err := DecodeFBX(t.Context(), input, func(ctx context.Context, name string) ([]byte, error) {
			t.Fatalf("out-of-directory resource passed to resolver %s", name)
			return nil, nil
		}); err == nil {
			t.Fatalf("accepted %q", name)
		}
	}
}
