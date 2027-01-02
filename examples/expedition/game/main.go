// Pine Crossing is a Studio preview with two replaceable Go services.
package main

import (
	"context"
	"encoding/json"
	"image"
	"log"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/preview"
	"github.com/trogonengine/trogon/content/plugin"
	"github.com/trogonengine/trogon/content/plugin/trail"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/simulation/navigation"
)

func worker(name string, op uint32, rss uint64) *plugin.Live {
	root := os.Getenv("TROGON_EXPEDITION")
	dir := filepath.Join(root, name)
	exe := dir + "-initial"
	w, err := plugin.NewLive(plugin.Config{ID: "trail." + name, Path: exe, Optional: true, Timeout: 350 * time.Millisecond, MaxResidentBytes: rss << 20, MaxMemoryBytes: 1536 << 20}, dir, op)
	if err != nil {
		log.Fatal(err)
	}
	src, e := os.Stat(filepath.Join(dir, "main.go"))
	if bin, err := os.Stat(exe); e == nil && (err != nil || src.ModTime().After(bin.ModTime())) {
		w.Rebuild()
	}
	return w
}

func main() {
	g := &game{forest: worker("forest", trail.Generate, 64), scout: worker("scout", trail.Route, 48), generate: true}
	if err := preview.Run(core.NewApp(g, g.forest, g.scout), g.draw, g.forest, g.scout); err != nil {
		log.Fatal(err)
	}
}

const cols, rows = 25, 15

func initial(seed uint64) trail.Request {
	return trail.Request{Width: cols, Height: rows, Seed: seed, Start: nav.Cell{X: 1, Z: 7}, Goal: nav.Cell{X: 23, Z: 7}}
}

type game struct {
	core.BasePlugin
	forest, scout             *plugin.Live
	board                     trail.Board
	remaining                 []nav.Cell
	x, z                      float64
	paused, generate, restart bool
	view                      layout
	target                    *nav.Cell
	notice                    string
}

func (*game) ID() string { return "trail.courier" }

func (g *game) Build(app *core.App) error {
	return app.AddSystem(core.FixedUpdate, core.System{
		Name: "trail.move", ReadsRes: core.Types(core.T[*core.InputSnapshot]()),
		Run: func(ctx *core.SystemCtx) {
			keys := ctx.MustResource[*core.InputSnapshot]()
			if keys.Pressed(core.DeviceKeyboard, platform.KeySpace) {
				g.paused = !g.paused
			}
			if keys.Pressed(core.DeviceKeyboard, platform.KeyN) {
				g.generate = true
			}
			if keys.Pressed(core.DeviceKeyboard, platform.KeyR) {
				g.restart = true
			}
			if keys.Pressed(core.DeviceMouse, platform.MouseLeft) {
				x, y := keys.Pointer()
				if c, ok := g.view.cell(int(x), int(y)); ok {
					g.target = &c
				}
			}
			if !g.paused {
				g.step()
			}
		},
	})
}

func (g *game) step() {
	if len(g.remaining) == 0 {
		return
	}
	next := g.remaining[0]
	dx, dz := float64(next.X)-g.x, float64(next.Z)-g.z
	d := math.Hypot(dx, dz)
	const speed = 0.055
	if d <= speed {
		g.x, g.z = float64(next.X), float64(next.Z)
		g.remaining = g.remaining[1:]
	} else {
		g.x += speed * dx / d
		g.z += speed * dz / d
	}
}

func (g *game) current() trail.Board {
	b := g.board
	b.Start = nav.Cell{X: int(math.Round(g.x)), Z: int(math.Round(g.z))}
	return b
}

// Always return through the centre of the current cell on a mid-step replan.
// Only the segments starting at that centre have been collision checked.
func (g *game) commit(b trail.Board, path []nav.Cell, reset bool) {
	g.board = b
	if reset {
		g.x, g.z = float64(b.Start.X), float64(b.Start.Z)
	}
	if g.x == float64(b.Start.X) && g.z == float64(b.Start.Z) {
		path = path[1:]
	}
	g.remaining = path
	g.notice = ""
}

func (g *game) plan(ctx context.Context, b trail.Board, replace bool) ([]nav.Cell, bool, error) {
	if _, err := b.Grid(); err != nil {
		return nil, false, err
	}
	data, err := json.Marshal(b)
	if err != nil {
		return nil, false, err
	}
	var path []nav.Cell
	validate := func(reply []byte) error {
		var err error
		path, err = b.CheckRoute(reply)
		return err
	}
	if replace {
		ok, err := g.scout.ApplyChecked(ctx, data, validate)
		return path, ok, err
	}
	reply, err := g.scout.Call(ctx, trail.Route, data)
	if err != nil {
		return nil, false, err
	}
	err = validate(reply)
	return path, err == nil, err
}

func (g *game) mapAndRoute(ctx context.Context, r trail.Request, replace bool) {
	data, err := json.Marshal(r)
	if err != nil {
		g.notice = "Invalid map request"
		return
	}
	var b trail.Board
	var path []nav.Cell
	validate := func(tiles []byte) error {
		b = trail.Board{Request: r, Tiles: tiles}
		var err error
		path, _, err = g.plan(ctx, b, false)
		return err
	}
	var ok bool
	if replace {
		ok, err = g.forest.ApplyChecked(ctx, data, validate)
	} else {
		var tiles []byte
		tiles, err = g.forest.Call(ctx, trail.Generate, data)
		if err == nil {
			err = validate(tiles)
		}
		ok = err == nil
	}
	if err != nil {
		g.notice = "Map unavailable - check plugins"
		return
	}
	if ok {
		g.commit(b, path, !replace || g.board.Tiles == nil)
	}
}

// Only the preview host owns the simulation. No process calls on movement ticks.
func (g *game) update(ctx context.Context) {
	if g.restart {
		g.restart = false
		for _, w := range []*plugin.Live{g.forest, g.scout} {
			if w.PreviewStatus().PID == 0 {
				if err := w.Restart(); err != nil {
					w.Rebuild()
				}
			}
		}
		g.notice = ""
		if g.board.Tiles == nil {
			g.generate = true
		}
	}
	if g.scout.Status().Ready {
		b := g.current()
		if b.Tiles == nil {
			// Allow recovery even when no playable map has been committed yet.
			b = trail.Board{Request: initial(2), Tiles: make([]byte, cols*rows)}
		}
		path, ok, err := g.plan(ctx, b, true)
		if err != nil {
			g.notice = "Route update rejected"
		} else if ok {
			if g.board.Tiles == nil {
				g.generate = true
			} else {
				g.commit(b, path, false)
			}
		}
	}
	if g.forest.Status().Ready {
		r := initial(2)
		if g.board.Tiles != nil {
			r = g.current().Request
		}
		g.mapAndRoute(ctx, r, true)
	}
	if g.generate {
		g.generate = false
		g.target = nil
		seed := g.board.Seed + 1
		if g.board.Tiles == nil {
			seed = 2
		}
		g.mapAndRoute(ctx, initial(seed), false)
	} else if g.target != nil && g.board.Tiles != nil {
		b := g.current()
		b.Goal = *g.target
		path, ok, _ := g.plan(ctx, b, false)
		if ok {
			g.commit(b, path, false)
		} else {
			g.notice = "No route - try open ground"
		}
	}
	g.target = nil
}

func (g *game) draw(dst *image.RGBA) error {
	g.update(context.Background())
	g.view = fit(dst.Rect)
	g.paint(dst)
	return nil
}
