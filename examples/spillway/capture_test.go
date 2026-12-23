package main

import (
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestVulkanSpillway(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires Vulkan")
	}
	dir := t.TempDir()
	capture := func(data []byte) {
		t.Helper()
		sim, err := newSimulation(data)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := sim.app.Shutdown(); err != nil {
				t.Error(err)
			}
		}()
		s := &scene{sim: sim, rays: true, year: .54, yaw: .18}
		if err := offscreen(s, settings(true), dir, 320, data != nil); err != nil {
			t.Fatal(err)
		}
	}
	capture(nil)
	data, err := os.ReadFile(filepath.Join(dir, "spillway.json"))
	if err != nil {
		t.Fatal(err)
	}
	capture(data)
	read := func(name string) image.Image {
		t.Helper()
		f, err := os.Open(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		img, err := png.Decode(f)
		if err != nil {
			t.Fatal(err)
		}
		if img.Bounds() != image.Rect(0, 0, 320, 180) {
			t.Fatal(img.Bounds())
		}
		return img
	}
	// Compare the scene against its own checkpoint. Stochastic lighting
	// and a new temporal sequence can change individual pixels.
	diff := func(a, b image.Image) float64 {
		var sum float64
		for y := range a.Bounds().Dy() {
			for x := range a.Bounds().Dx() {
				r, g, bl, _ := a.At(x, y).RGBA()
				rr, gg, bb, _ := b.At(x, y).RGBA()
				sum += math.Abs(float64(r)-float64(rr)) + math.Abs(float64(g)-float64(gg)) + math.Abs(float64(bl)-float64(bb))
			}
		}
		return sum / (65535 * 3 * float64(a.Bounds().Dx()*a.Bounds().Dy()))
	}
	gate, breach, flood, restored := read("01-gate"), read("02-breach"), read("03-flood"), read("restored")
	a, b, c := diff(gate, breach), diff(breach, flood), diff(flood, restored)
	t.Logf("impact %.4f, flood %.4f, reload %.4f", a, b, c)
	if a < .003 || b < .025 || c > .01 || c >= a {
		t.Fatal("missing visual progression or lost state")
	}
}
