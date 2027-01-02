// Command dunes renders migrating dunes under low, shadowed sunlight.
package main

import (
	"context"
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

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
	"github.com/trogonengine/trogon/graphics/render/window"
)

func settings() render.Config {
	return render.Config{AntiAliasing: render.AAFXAA, ShadowSize: 1024, ProbeSize: 32, DisableRayTracing: true, NoBackgroundPrewarm: true}
}

type options struct {
	out                         string
	width, frames, fps          int
	demo, storm, noRays, noSand bool
	glide                       bool
}

func (o options) capture() (err error) {
	if err = os.MkdirAll(o.out, 0755); err != nil {
		return err
	}
	backend := gfx.Backend(os.Getenv("GOD3_GFX_BACKEND"))
	if backend == "" {
		backend = gfx.BackendVulkan
	}
	dev, err := wgpu.Open(wgpu.Config{Backend: backend})
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, dev.Close()) }()
	r, err := render.New(dev, settings())
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, r.Close()) }()
	var s scene
	if err = s.build(r, o); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, s.sand.Close()) }()
	if err = r.PrewarmBuiltins(); err != nil {
		return err
	}
	if err = r.PrewarmMaterials(); err != nil {
		return err
	}
	fmt.Printf("%s   GPU deformation %v\n", dev.Caps().Backend, s.sand.GPU())
	w, h := o.width, o.width*9/16
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	var p gfx.FramePacket
	count := o.frames
	if count == 0 {
		count = 3
	}
	start := s.wind.tick
	for i := range count {
		offset := i * core.DefaultTickRate / o.fps
		if o.frames == 0 {
			offset = i * 3 * core.DefaultTickRate
		}
		for s.wind.tick < start+uint64(offset) {
			s.advance()
		}
		p.Reset()
		p.Frame = uint64(i + 1)
		if err = s.frame(&p, uint32(w), uint32(h), gfx.TargetOffscreen); err != nil {
			return err
		}
		if err = readFrame(r, &p, img.Pix); err != nil {
			return err
		}
		path := filepath.Join(o.out, fmt.Sprintf("dunes-%04d.png", i))
		f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
		if e != nil {
			return e
		}
		if err = errors.Join(png.Encode(f, img), f.Close()); err != nil {
			return err
		}
		if i%o.fps == 0 || o.frames == 0 || i == count-1 {
			fmt.Printf("tick %d   %s\n", p.Tick, path)
		}
	}
	return nil
}

func readFrame(r *render.Renderer, p *gfx.FramePacket, pixels []byte) error {
	deadline := time.Now().Add(2 * time.Minute)
	for {
		if err := r.Render(p); err != nil {
			return err
		}
		if !r.Settled(0).Incomplete {
			return r.ReadView(0, pixels)
		}
		if time.Now().After(deadline) {
			return errors.New("rendering did not settle")
		}
		time.Sleep(time.Millisecond)
	}
}

func run() error {
	var o options
	flag.StringVar(&o.out, "out", "", "capture PNGs to a directory instead of opening a window")
	flag.IntVar(&o.width, "width", 1024, "window or capture width")
	flag.IntVar(&o.frames, "frames", 0, "number of PNGs, zero captures three stills three seconds apart")
	flag.IntVar(&o.fps, "fps", 30, "sampling rate for a frame sequence")
	flag.BoolVar(&o.demo, "demo", false, "play an eight-second windowed sequence and exit")
	flag.BoolVar(&o.glide, "glide", false, "glide down towards the nearest crest and rise again")
	flag.BoolVar(&o.storm, "storm", false, "start with stronger wind")
	flag.BoolVar(&o.noRays, "no-rays", false, "disable sun shafts")
	flag.BoolVar(&o.noSand, "no-sand", false, "hide airborne sand")
	flag.Parse()
	if o.frames < 0 || o.fps < 1 || o.fps > core.DefaultTickRate || o.width < 160 || o.width > 3840 || (o.frames > 0 && o.out == "") {
		return errors.New("use -width 160..3840, -fps 1..60 and -out for a frame sequence")
	}
	if o.out != "" {
		return o.capture()
	}
	win := window.NewPlugin(window.Config{Width: o.width, Height: o.width * 9 / 16, Title: "Dunes   /   Arrows move   /   C glide   /   W wind   /   G rays   /   P sand   /   Space pause"})
	draw := render.NewPlugin(settings())
	player := &player{options: o}
	app := core.NewApp(win, wgpu.NewPlugin(wgpu.Config{}), draw, player)
	err := win.Drive(context.Background(), app)
	return errors.Join(err, draw.Err(), player.err)
}

func main() {
	runtime.LockOSThread()
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
