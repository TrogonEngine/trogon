// The live launcher copies this main package into one directory per worker.
package main

import (
	"encoding/binary"
	"errors"
	"log"
	"os"

	"github.com/trogonengine/core"
	"github.com/trogonengine/trogon/plugin"
)

const (
	fly = plugin.FirstOperation + iota
	crash
	exceed
	restore
)

const mib = 1 << 20

type companion struct {
	core.BasePlugin
	ticks   uint64
	scratch []byte
}

func (*companion) ID() string { return "flight.companion" }
func (b *companion) Build(app *core.App) error {
	return app.AddSystem(core.FixedUpdate, core.System{Name: "flight.glide", Run: func(*core.SystemCtx) { b.ticks += 1 }})
}

func serveCompanion() error {
	bird := new(companion)
	app := core.NewApp(bird)
	return plugin.ServeApp(os.Stdin, os.Stdout, app, func(op uint32, data []byte) ([]byte, error) {
		switch op {
		case restore:
			if len(data) != 8 {
				return nil, errors.New("expected one flight counter")
			}
			bird.ticks = binary.LittleEndian.Uint64(data)
			return binary.LittleEndian.AppendUint64(nil, bird.ticks), nil
		case crash:
			panic("deliberate companion failure")
		case exceed:
			// One bounded allocation. Touch each page so RSS reflects it.
			bird.scratch = make([]byte, 48*mib)
			for i := 0; i < len(bird.scratch); i += 4096 {
				bird.scratch[i] = 1
			}
		case fly:
		default:
			return nil, errors.New("unknown command")
		}
		err := (core.ManualDriver{}).Step(app)
		return binary.LittleEndian.AppendUint64(nil, bird.ticks), err
	})
}

func main() {
	if err := serveCompanion(); err != nil {
		log.Fatal(err)
	}
}
