// Package preview runs a game in a child process embedded in Studio's scene
// viewport. The game owns its core.App and registers plugins as usual.
package preview

import (
	"errors"
	"image"
	"os"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/editor/internal/framepipe"
	"github.com/trogonengine/trogon/editor/preview/control"
)

// pausedFor is a wait that only a pause makes: Studio asks for the next
// frame as soon as it has one.
const pausedFor = time.Second / 10

// Run starts app, feeds it input and elapsed time, draws into the borrowed
// viewport after each frame, and shuts down on EOF. Reserve stdout for
// frames and log to stderr. Draw must fill the image and must not retain it.
// Optionally expose live workers to the Studio inspector. Register them in
// app as usual and pass the same handles here in stable display order.
func Run(app *core.App, draw func(*image.RGBA) error, workers ...control.Worker) (err error) {
	if app == nil || draw == nil {
		return errors.New("preview: missing app or draw callback")
	}
	if err := app.Start(); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, app.Shutdown()) }()
	quit := errors.New("preview quit")
	const frame = time.Second / 60
	last := time.Now().Add(-frame)
	idle := last // since when the game waits for a request
	err = framepipe.Serve(os.Stdin, os.Stdout, func(img *image.RGBA, events []core.InputEvent, slow int) error {
		for _, ev := range events {
			app.Input().Push(ev)
		}
		now := time.Now()
		dt := now.Sub(last) / time.Duration(slow)
		if now.Sub(idle) > pausedFor {
			dt = frame // Studio held the game: that time did not pass in it
		}
		last = now
		defer func() { idle = time.Now() }()
		if err := app.Frame(dt); err != nil {
			return err
		}
		if app.QuitRequested() {
			return quit
		}
		return draw(img)
	}, workers...)
	if err == quit {
		return nil
	}
	return err
}
