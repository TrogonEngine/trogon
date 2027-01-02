// Command spillway plays a breakable sluice and captures a fixed-tick sequence.
package main

import (
	"errors"
	"flag"
	"fmt"
	"image"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
)

func writeNew(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0644)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	return errors.Join(err, f.Close())
}

func (s *scene) capture(dir string, w uint32, reload bool) error {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	h := w * 9 / 16
	img := image.NewNRGBA(image.Rect(0, 0, int(w), int(h)))
	var p gfx.FramePacket
	var frame uint64
	shoot := func(name string) error {
		p.Reset()
		p.Tick = s.sim.tick
		if err := s.frame(&p, w, h, gfx.TargetOffscreen); err != nil {
			return err
		}
		deadline := time.Now().Add(2 * time.Minute)
		// Reject history from the previous shot. Settle two subsequent
		// samples at the same tick without advancing water or smoke.
		p.Views[0].Lens.Cut = true
		for i := 0; i < 3; {
			frame++
			p.Frame = frame
			if err := s.r.Render(&p); err != nil {
				return err
			}
			if !s.r.Settled(0).Incomplete {
				i++
				p.Views[0].Lens.Cut = false
			} else if time.Now().After(deadline) {
				return fmt.Errorf("shaders did not settle for %s", name)
			}
		}
		if err := s.r.ReadView(0, img.Pix); err != nil {
			return err
		}
		path := filepath.Join(dir, name+".png")
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0644)
		if err != nil {
			return err
		}
		err = errors.Join(png.Encode(f, img), f.Close())
		if err == nil {
			fmt.Printf("tick %d   %s\n", s.sim.tick, path)
		}
		return err
	}
	if reload {
		return shoot("restored")
	}
	shots := map[int]string{60: "01-gate", 86: "02-breach", 180: "03-flood"}
	for i := 1; i <= 180; i++ {
		if i == 61 {
			if err := s.sim.launch(); err != nil {
				return err
			}
		}
		if err := s.advance(); err != nil {
			return err
		}
		if name := shots[i]; name != "" {
			if err := shoot(name); err != nil {
				return err
			}
		}
	}
	data, err := s.sim.save()
	if err != nil {
		return err
	}
	return writeNew(filepath.Join(dir, "spillway.json"), data)
}

func offscreen(s *scene, cfg render.Config, dir string, width uint32, reload bool) (err error) {
	backend := gfx.Backend(os.Getenv("GOD3_GFX_BACKEND"))
	if backend == "" {
		backend = gfx.BackendVulkan
	}
	dev, err := wgpu.Open(wgpu.Config{Backend: backend})
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, dev.Close()) }()
	if s.r, err = render.New(dev, cfg); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, s.r.Close()) }()
	if err = s.build(); err != nil {
		return err
	}
	if err = s.r.PrewarmBuiltins(); err != nil {
		return err
	}
	if err = s.r.PrewarmMaterials(); err != nil {
		return err
	}
	return s.capture(dir, width, reload)
}

func settings(rays bool) render.Config {
	return render.Config{
		GroundGrid: side, SmokeGrid: 24, RayReservoirs: rays, DisableRayTracing: !rays,
		AntiAliasing: render.AATemporal, ShadowSize: 512, ProbeSize: 32, NoBackgroundPrewarm: true,
	}
}

func run() (err error) {
	out := flag.String("out", "", "capture PNGs and a checkpoint instead of opening a window")
	load := flag.String("load", "", "start at a saved spillway checkpoint")
	width := flag.Int("width", 960, "window or capture width in pixels")
	demo := flag.Bool("demo", false, "automatically play the windowed sequence once and exit")
	rays := flag.Bool("rays", true, "sample ray-traced reflections")
	year := flag.Float64("year", .54, "fraction of the year since spring")
	flag.Parse()
	if *width < 128 || *width > 3840 || !(*year >= 0 && *year < 1) {
		return fmt.Errorf("choose a width of 128..3840 and a year fraction in [0,1)")
	}
	var saved []byte
	if *load != "" {
		if saved, err = os.ReadFile(*load); err != nil {
			return err
		}
	}
	s := &scene{rays: *rays, year: *year, yaw: .18}
	if s.sim, err = newSimulation(saved); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, s.sim.app.Shutdown()) }()
	cfg := settings(*rays)
	if *out != "" {
		return offscreen(s, cfg, *out, uint32(*width), saved != nil)
	}
	return play(s, cfg, *width, *demo)
}

func main() {
	runtime.LockOSThread()
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
