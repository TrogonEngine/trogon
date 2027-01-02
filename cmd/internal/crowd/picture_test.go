package crowd_test

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/cmd/internal/crowd"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
)

// picture writes what the camera sees.
func (g *game) picture(name string, width, height int) *image.RGBA {
	g.Helper()
	r := g.app.MustResource[gfx.Renderer]()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	if err := r.ReadView(0, img.Pix); err != nil {
		g.Fatal(err)
	}
	f, err := os.Create(filepath.Join(os.Getenv("TROGON_CROWD_OUT"), name+".png"))
	if err != nil {
		g.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		g.Fatal(err)
	}
	return img
}

// TestPictures makes pictures for a person to look at.
func TestPictures(t *testing.T) {
	if os.Getenv("TROGON_CROWD_OUT") == "" {
		t.Skip("set TROGON_CROWD_OUT to a directory for the pictures")
	}
	g := start(t, setup{seed: 42, device: wgpu.NewPlugin(wgpu.Config{}), width: 1920, height: 1080})
	follow := map[uint64]string{120: "followa", 400: "followb", 590: "followc"}
	said := uint64(0)
	for g.at.Scene.Act != crowd.ActOver {
		g.tick()
		if g.at.Tick < 60 {
			time.Sleep(10 * time.Millisecond) // uploads
		}
		switch {
		case follow[g.at.Tick] != "":
			g.picture(follow[g.at.Tick], 1920, 1080)
		case g.at.Scene.Act == crowd.ActTurn && g.at.Scene.Since == 29:
			g.picture("turn", 1920, 1080)
		case g.at.Scene.Act == crowd.ActSay:
			if said = g.at.Scene.Since; said%24 == 12 {
				g.picture("say"+string(rune('a'+said/24)), 1920, 1080)
			}
		case g.at.Scene.Act == crowd.ActLeave && g.at.Scene.Since == 100:
			g.picture("leave", 1920, 1080)
		}
	}
}

// TestWalkPictures follows one person from the side.
func TestWalkPictures(t *testing.T) {
	if os.Getenv("TROGON_CROWD_OUT") == "" {
		t.Skip("set TROGON_CROWD_OUT to a directory for the pictures")
	}
	g := start(t, setup{seed: 42, device: wgpu.NewPlugin(wgpu.Config{}), width: 640, height: 900, free: true})
	for _, who := range []int{0, 4, 11} {
		for n := range 200 {
			p := g.place(who)
			left := p.Rotation.Rotate(mgl32.Vec3{3.2, 1.0, .4})
			g.look(p.Position.Add(left), p.Position.Add(mgl32.Vec3{0, .85, 0}), .62)
			g.tick()
			if g.at.Tick < 60 {
				time.Sleep(10 * time.Millisecond)
			}
			if n >= 136 && n%8 == 0 {
				g.picture("walk"+string(rune('a'+who))+string(rune('a'+(n-136)/8)), 640, 900)
			}
		}
	}
}

// TestDistancePictures looks at the same moment from near, from the middle
// and from far. Then it looks at one person from where presence stops to
// move the toes on their own, a little nearer and a little farther, with
// Detail and without.
func TestDistancePictures(t *testing.T) {
	if os.Getenv("TROGON_CROWD_OUT") == "" {
		t.Skip("set TROGON_CROWD_OUT to a directory for the pictures")
	}
	const fov = .7
	var adaptive, full *image.RGBA
	for _, c := range []struct {
		name          string
		detail        float32
		away          float32 // metres
		width, height uint32
	}{
		{"near", 0, 6, 1920, 1080}, {"middle", 0, 18, 1920, 1080}, {"far", 0, 55, 1920, 1080},
		{"change-before", 0, 30, 1920, 1080}, {"change-after", 0, 44, 1920, 1080}, {"change-after-in-full", -1, 44, 1920, 1080},
	} {
		g := start(t, setup{seed: 42, device: wgpu.NewPlugin(wgpu.Config{}), width: c.width, height: c.height, detail: c.detail, free: true})
		for range 420 {
			who := g.busy()
			side := g.place(who).Rotation.Rotate(mgl32.Vec3{.75, .28, .6}.Normalize())
			at := g.place(who).Position.Add(mgl32.Vec3{0, .9, 0})
			eye := at.Add(side.Mul(c.away))
			if h, ok := g.land.Height(eye[0], eye[2]); ok {
				eye[1] = max(eye[1], h+1.6)
			}
			g.look(eye, at, fov)
			g.tick()
			if g.at.Tick < 60 || g.at.Tick > 400 {
				time.Sleep(10 * time.Millisecond)
			}
		}
		img := g.picture(c.name, int(c.width), int(c.height))
		switch c.name {
		case "change-after":
			adaptive = img
		case "change-after-in-full":
			full = img
		}
	}
	// Compare the walkers in the central quarter of each dimension at
	// the same tick and distance. Leave the sky and distant hills out.
	if adaptive == nil || full == nil || adaptive.Bounds() != full.Bounds() {
		t.Fatal("missing or mismatched transition captures")
	}
	w, h := full.Bounds().Dx(), full.Bounds().Dy()
	region := image.Rect(3*w/8, 3*h/8, 5*w/8, 5*h/8)
	var delta int
	for y := region.Min.Y; y < region.Max.Y; y++ {
		for x := region.Min.X; x < region.Max.X; x++ {
			i := full.PixOffset(x, y)
			for channel := range 3 {
				d := int(adaptive.Pix[i+channel]) - int(full.Pix[i+channel])
				delta += max(d, -d)
			}
		}
	}
	mean := float64(delta) / float64(region.Dx()*region.Dy()*3)
	t.Logf("44 m central crop mean absolute RGB difference %.3f/255", mean)
	if mean > 1 {
		t.Errorf("adaptive detail differs from full by more than one RGB level on average")
	}
}

// busy is the person with the most others around, at the 100th tick, so that
// the camera follows one.
func (g *game) busy() int {
	if g.middle == 0 || g.at.Tick < 100 {
		most := -1
		for i := range crowd.People {
			n := 0
			for j := range crowd.People {
				if g.place(i).Position.Sub(g.place(j).Position).Len() < 7 {
					n++
				}
			}
			if n > most {
				most, g.middle = n, i
			}
		}
	}
	return g.middle
}
