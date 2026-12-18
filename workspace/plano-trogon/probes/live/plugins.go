// Optional companion birds for Studio's live flight demo. This file is copied
// alongside the example. Each isolated child watches its own Go main package.
package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"log"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/platform"
	"github.com/trogonengine/editor/preview/control"
	"github.com/trogonengine/trogon/plugin"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

const (
	fly = plugin.FirstOperation + iota
	crash
	exceed
	restore
)

const mib = 1 << 20

type service struct {
	worker                *plugin.Live
	name                  string
	tint                  color.RGBA
	limit, virtual, ticks uint64
	status, problem       string
}

type flock struct {
	core.BasePlugin
	birds                  [2]service
	crash, exceed, restart bool
	selected               int
	rssDelta, vmDelta      int64
	notice                 string
}

func (*flock) ID() string { return "flight.flock" }
func (f *flock) Build(app *core.App) error {
	return app.AddSystem(core.FixedUpdate, core.System{
		Name: "flight.controls", ReadsRes: core.Types(core.T[*core.InputSnapshot]()),
		Run: func(ctx *core.SystemCtx) {
			keys := ctx.MustResource[*core.InputSnapshot]()
			f.crash = f.crash || keys.Pressed(core.DeviceKeyboard, platform.KeyC)
			f.exceed = f.exceed || keys.Pressed(core.DeviceKeyboard, platform.KeyM)
			f.restart = f.restart || keys.Pressed(core.DeviceKeyboard, platform.KeyR)
			pressed := func(k platform.Key) bool { return keys.Pressed(core.DeviceKeyboard, k) }
			if pressed(platform.Key1) {
				f.selected = 0
				f.notice = ""
			}
			if pressed(platform.Key2) {
				f.selected = 1
				f.notice = ""
			}
			if pressed(platform.KeyEqual) {
				f.rssDelta += 64
			}
			if pressed(platform.KeyMinus) {
				f.rssDelta -= 64
			}
			if pressed(platform.KeyLeftBracket) {
				f.vmDelta -= 128
			}
			if pressed(platform.KeyRightBracket) {
				f.vmDelta += 128
			}
		},
	})
}

// Exchange outside FixedUpdate. A failed service stays stopped until R.
func (s *service) step(op uint32, restart bool) {
	before := s.ticks
	swapped := false
	if s.worker.Status().Ready {
		// The last successful tick is the authoritative flight state.
		if ok, _ := s.worker.Apply(context.Background(), binary.LittleEndian.AppendUint64(nil, s.ticks)); ok {
			s.status = ""
			swapped = true
		}
	}
	status := s.worker.Status()
	s.limit, s.virtual = status.MaxResidentBytes/mib, status.MaxMemoryBytes/mib
	if s.problem != status.Problem {
		s.problem = status.Problem
		if s.problem != "" {
			s.report(before, status)
		}
	}
	if s.status != "" {
		if !restart {
			return
		}
		if err := s.worker.Restart(); err != nil {
			s.status = "retry failed"
			return
		}
		s.status = ""
	}
	payload, err := s.worker.Call(context.Background(), op, nil)
	if err != nil || len(payload) != 8 {
		s.status = "stopped"
		if errors.Is(err, plugin.ErrMemoryLimit) {
			s.status = "RSS limit"
		}
		return
	}
	s.ticks = binary.LittleEndian.Uint64(payload)
	if swapped {
		s.report(before, status)
	}
}

// The launcher creates this directory for the demo. Keep diagnostics off
// stdout, which belongs to the preview protocol.
func (s *service) report(before uint64, status plugin.LiveStatus) {
	file, err := os.OpenFile(filepath.Join(companionDir, "reload.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return
	}
	defer file.Close()
	_ = json.NewEncoder(file).Encode(struct {
		Name          string
		Before, After uint64
		plugin.LiveStatus
	}{s.name, before, s.ticks, status})
}

func (f *flock) adjustLimits() {
	if f.rssDelta == 0 && f.vmDelta == 0 {
		return
	}
	s := &f.birds[f.selected]
	rss, vm := int64(s.limit)+f.rssDelta, int64(s.virtual)+f.vmDelta
	f.rssDelta, f.vmDelta = 0, 0
	f.notice = ""
	if status := s.worker.Status(); status.Building || status.Ready {
		return
	}
	if rss < 1 || vm < rss || vm >= 1<<43 {
		f.notice = "Keep both limits positive and RSS within the VM ceiling"
		return
	}
	if err := s.worker.SetLimits(uint64(rss)*mib, uint64(vm)*mib); err != nil {
		f.notice = err.Error()
	}
}

func (f *flock) draw(dst *image.RGBA) {
	f.adjustLimits()
	w, h := dst.Rect.Dx(), dst.Rect.Dy()
	u := max(1, min(w, h)/168)
	box := func(x, y, dx, dy int, c color.RGBA) {
		draw.Draw(dst, image.Rect(x, y, x+dx, y+dy), image.NewUniform(c), image.Point{}, draw.Src)
	}
	ink := color.RGBA{16, 39, 53, 255}
	label := func(x, y int, text string) {
		d := font.Drawer{Dst: dst, Src: image.White, Face: basicfont.Face7x13, Dot: fixed.P(x, y)}
		d.DrawString(text)
	}
	box(8, 8, min(w-16, 568), 62, ink)
	for i := range f.birds {
		s := &f.birds[i]
		op := uint32(fly)
		if i == 0 && f.crash {
			op = crash
		}
		if i == 1 && f.exceed {
			op = exceed
		}
		s.step(op, f.restart)
		state := s.status
		if state == "" {
			state = "flying"
			status := s.worker.Status()
			switch {
			case status.Building:
				state = "building"
			case status.Problem != "":
				state = "kept old"
			case status.Generation > 0:
				state = fmt.Sprintf("v%d %dms", status.Generation, status.Build.Milliseconds())
			}
			t := float64(s.ticks) * .045
			x := w*(6+i*2)/10 + int(math.Cos(t*.4)*12)*u
			y := h*(5-i*2)/10 + int(math.Sin(t)*6)*u
			box(x-10*u, y, u*15, u*4, ink)
			box(x-4*u, y-2*u, 9*u, 8*u, ink)
			box(x-3*u, y, 7*u, 5*u, s.tint)
			box(x+2*u, y-3*u, 4*u, 4*u, ink)
			box(x+3*u, y-2*u, u, u, color.RGBA{255, 255, 239, 255})
			box(x+6*u, y, 3*u, u, color.RGBA{255, 190, 71, 255})
			box(x-6*u, y+int(3*math.Sin(4*t))*u, 7*u, 3*u, ink)
		}
		usage, ok := s.worker.Memory()
		usageText := "no sample"
		if ok {
			usageText = fmt.Sprintf("RSS %5.1f  peak %5.1f", float64(usage.ResidentBytes)/mib, float64(usage.PeakResidentBytes)/mib)
		}
		if i == f.selected {
			box(15, 14+18*i, 12, 12, color.RGBA{255, 255, 255, 255})
		}
		box(17, 16+18*i, 8, 8, s.tint)
		label(32, 24+18*i, fmt.Sprintf("%-5s %-12s %-21s / %4d MiB    VM cap %d MiB", s.name, state, usageText, s.limit, s.virtual))
	}
	hint := "1/2 select   -/= RSS   [/] VM   C crash Teal   M Amber +48 MiB   R restart"
	for i := range f.birds {
		if problem := f.birds[i].problem; problem != "" {
			hint = f.birds[i].name + ": " + strings.Join(strings.Fields(problem), " ")
			hint = hint[:min(len(hint), 76)]
			break
		}
	}
	if f.notice != "" {
		hint = f.notice
	}
	label(17, 61, hint)
	f.crash, f.exceed, f.restart = false, false, false
}

func withPlugins(player *flight) (*core.App, func(*image.RGBA) error, []control.Worker) {
	var err error
	f := &flock{birds: [2]service{
		{name: "Teal", tint: color.RGBA{65, 225, 200, 255}, limit: tealMiB, virtual: tealVirtualMiB},
		{name: "Amber", tint: color.RGBA{255, 186, 63, 255}, limit: amberMiB, virtual: amberVirtualMiB},
	}}
	for i := range f.birds {
		s := &f.birds[i]
		s.worker, err = plugin.NewLive(plugin.Config{
			ID: "flight." + s.name, Path: filepath.Join(companionDir, s.name+"-initial"), Optional: true,
			MaxResidentBytes: s.limit * mib, MaxMemoryBytes: s.virtual * mib, Timeout: 500 * time.Millisecond,
		}, filepath.Join(companionDir, s.name), restore)
		if err != nil {
			log.Fatal(err)
		}
		// If Play was stopped when the source changed, catch up after startup.
		src, srcErr := os.Stat(filepath.Join(companionDir, s.name, "main.go"))
		bin, binErr := os.Stat(filepath.Join(companionDir, s.name+"-initial"))
		if srcErr == nil && (binErr != nil || src.ModTime().After(bin.ModTime())) {
			s.worker.Rebuild()
		}
	}
	return core.NewApp(player, f, f.birds[0].worker, f.birds[1].worker), func(dst *image.RGBA) error {
		if err := player.paint(dst); err != nil {
			return err
		}
		f.draw(dst)
		return nil
	}, []control.Worker{f.birds[0].worker, f.birds[1].worker}
}
