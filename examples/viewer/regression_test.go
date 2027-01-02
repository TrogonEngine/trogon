//go:build !js

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/graphics/scene3d"
)

func TestGallery(t *testing.T) {
	if _, e := exec.LookPath("node"); e != nil {
		t.Skip("gallery generator uses Node")
	}
	output, e := exec.Command("node", "-e", `require('./gallery.js'); console.log(JSON.stringify(Object.values(trogonStudies).flatMap(group=>Object.values(group).map(f=>f()))))`).Output()
	if e != nil {
		t.Fatal(e)
	}
	var recipes []json.RawMessage
	if err := json.Unmarshal(output, &recipes); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	graphStudies := 0
	for _, raw := range recipes {
		r, state, err := parseRecipe(string(raw))
		if err != nil {
			t.Fatalf("%s: %v", raw[:min(64, len(raw))], err)
		}
		if seen[r.Name] {
			t.Fatal("duplicate example", r.Name)
		}
		seen[r.Name] = true
		lo, hi, ok := r.Bounds()
		if !ok {
			t.Fatal("empty study", r.Name)
		}
		saved, err := saveStudy(string(raw), r, state.shaders)
		if err != nil {
			t.Fatalf("%s: save: %v", r.Name, err)
		}
		reopened, restored, err := parseRecipe(string(saved))
		if err != nil {
			t.Fatalf("%s: reopen: %v", r.Name, err)
		}
		a, b, ok := reopened.Bounds()
		if !ok || !lo.ApproxEqualThreshold(a, 1e-4) || !hi.ApproxEqualThreshold(b, 1e-4) ||
			reopened.Name != r.Name || restored.shaders != state.shaders {
			t.Fatalf("%s: bounds or shader inputs changed on reload", r.Name)
		}
		if checkShaderExports(t, r, state.shaders) {
			graphStudies++
		}
	}
	t.Logf("Reopened %d shader studies as both GLB and glTF", graphStudies)
	if graphStudies != 34 {
		t.Fatal("missing gallery shaders")
	}
	if len(seen) != 112 {
		t.Fatalf("got %d studies", len(seen))
	}
}

// Compare the generated shader for every graph in each format. Checking
// only the graph JSON would miss a missing image or invalid map binding.
func checkShaderExports(t *testing.T, root *object, inputs scene3d.ShaderInputs) bool {
	t.Helper()
	shaders := func(model *object) []string {
		var programs []string
		model.Visit(func(part *object) {
			if v := part.Geometry.VertexGraph(); v != nil {
				data, err := json.Marshal(v)
				if err != nil {
					t.Fatal(err)
				}
				programs = append(programs, string(data))
			}
			if part.Geometry == nil || part.Material == nil || part.Material.Graph == nil {
				return
			}
			text, err := part.Material.GLSL()
			if err != nil {
				t.Fatalf("%s: %v", root.Name, err)
			}
			programs = append(programs, text)
		})
		return programs
	}
	want := shaders(root)
	if len(want) == 0 {
		return false
	}
	scene := scene3d.New().Scene()
	scene.Add(root)
	scene.Shaders = inputs
	scene.Shaders.Time = .375
	scene.Shaders.Paused = true
	lo, hi, _ := root.Bounds()
	for _, binary := range []bool{true, false} {
		var buf bytes.Buffer
		write := root.WriteSceneGLTF
		if binary {
			write = root.WriteSceneGLB
		}
		if err := write(&buf); err != nil {
			t.Fatalf("%s: %v", root.Name, err)
		}
		var loaded *object
		var err error
		if binary {
			loaded, err = scene3d.DecodeGLB(buf.Bytes())
		} else {
			loaded, err = scene3d.DecodeGLTF(context.Background(), buf.Bytes(), nil)
		}
		if err != nil {
			t.Fatalf("%s: %v", root.Name, err)
		}
		a, b, ok := loaded.Bounds()
		if !ok || !lo.ApproxEqualThreshold(a, 1e-4) || !hi.ApproxEqualThreshold(b, 1e-4) {
			t.Fatalf("%s: posed bounds changed on export (binary=%t)", root.Name, binary)
		}
		if !slices.Equal(shaders(loaded), want) {
			t.Fatalf("%s: shader changed on export (binary=%t)", root.Name, binary)
		}
	}
	return true
}

// Compare 32x24 spatial samples of the canvas across engines or against a
// previous run. Exclude browser-dependent text, borders and live counters.
func TestWebGLFrames(t *testing.T) {
	dir := os.Getenv("SCENE3D_SHOTS")
	if dir == "" {
		t.Skip("set SCENE3D_SHOTS to the directory containing both smoke test runs")
	}
	prefix := os.Getenv("SCENE3D_REFERENCE")
	if prefix == "" {
		prefix = filepath.Join(dir, "firefox-webgl")
	}
	read := func(path string) []float64 {
		f, e := os.Open(path)
		if e != nil {
			t.Fatal(e)
		}
		defer f.Close()
		im, e := png.Decode(f)
		if e != nil {
			t.Fatal(e)
		}
		if im.Bounds().Dx() != 1080 || im.Bounds().Dy() != 720 {
			t.Fatalf("unexpected dimensions %v", im.Bounds())
		}
		values := make([]float64, 32*24*3)
		for y := 0; y < 24*23; y++ {
			for x := 0; x < 32*25; x++ {
				r, g, b, _ := im.At(x+10, y+76).RGBA()
				for c, v := range []uint32{r, g, b} {
					values[3*(y/23*32+x/25)+c] += float64(v) / (65535 * 23 * 25)
				}
			}
		}
		return values
	}
	for _, name := range []string{"radio", "robot", "portrait", "profile", "ortho", "graph", "helix", "fog", "grid", "columns", "knot", "finishes", "maps", "monitor", "aurora", "vases", "koi", "orrery", "bloom", "vessel", "flight", "ray", "lanterns", "kettle", "pinwheels", "octopus", "ferris", "opal", "solstice"} {
		t.Run(name, func(t *testing.T) {
			a, b := read(filepath.Join(dir, "chromium-webgl-"+name+".png")), read(prefix+"-"+name+".png")
			var sum, contrast float64
			for i, x := range a {
				delta := x - b[i]
				sum += delta * delta
				contrast += math.Abs(x - a[i%3])
			}
			rms := math.Sqrt(sum / float64(len(a)))
			t.Logf("canvas RMS %.4f", rms)
			if contrast/float64(len(a)) < .012 || rms > .085 {
				t.Errorf("blank or divergent canvas for %s", name)
			}
		})
	}
}
