// Package preview runs a game in a child process embedded in Studio's scene
// viewport. The game owns its core.App and registers plugins as usual.
package preview

import (
	"errors"
	"image"
	"os"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/internal/framepipe"
	"github.com/trogonengine/trogon/authoring/editor/preview/control"
	"github.com/trogonengine/trogon/foundation/core"
)

// pausedFor is a wait that only a pause makes: Studio asks for the next
// frame as soon as it has one.
const pausedFor = time.Second / 10

// Round up so a nominal 60 Hz frame can advance one whole tick.
const nominalFrame = (time.Second + 59) / 60

type previewClock struct {
	last time.Time // start of the preceding frame
	idle time.Time // when its picture was ready for Studio
}

func (c *previewClock) begin(now time.Time, slow int) time.Duration {
	dt := nominalFrame
	if !c.last.IsZero() {
		dt = now.Sub(c.last)
	}
	c.last = now
	if !c.idle.IsZero() && now.Sub(c.idle) > pausedFor {
		return nominalFrame // Studio held the game. A step advances one frame.
	}
	return dt / time.Duration(slow)
}

func (c *previewClock) complete(now time.Time) {
	// Studio counts the first picture, including shader compilation and
	// uploads, as startup. Keep up to one nominal frame of that work.
	// Subsequent draws count in full, even when they stall.
	if c.idle.IsZero() && now.Sub(c.last) > nominalFrame {
		c.last = now.Add(-nominalFrame)
	}
	c.idle = now
}

// Run starts app, feeds it input and elapsed time, draws into the borrowed
// viewport after each frame, and shuts down on EOF. Reserve stdout for
// frames and log to stderr. Draw must fill the image and must not retain it.
// Studio measures startup through the first picture. Its preparation
// contributes at most one 60 Hz interval to the simulation clock.
// Optionally expose live workers to the Studio inspector. Register them in
// app as usual and pass the same handles here in stable display order.
func Run(app *core.App, draw func(*image.RGBA) error, workers ...control.Worker) error {
	return run(app, draw, nil, workers...)
}

func run(app *core.App, draw func(*image.RGBA) error, state *framepipe.State, workers ...control.Worker) (err error) {
	if app == nil || draw == nil {
		return errors.New("preview: missing app or draw callback")
	}
	if err := app.Start(); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, app.Shutdown()) }()
	var drew, finished bool
	if dir := os.Getenv("TROGON_TRAIN_PGO"); dir != "" {
		stop, startErr := stageProfile(dir)
		if startErr != nil {
			return startErr
		}
		defer func() { err = errors.Join(err, stop(drew && finished)) }()
	}
	quit := errors.New("preview quit")
	var clock previewClock
	err = framepipe.ServeWithState(os.Stdin, os.Stdout, func(img *image.RGBA, events []core.InputEvent, slow int) error {
		for _, ev := range events {
			app.Input().Push(ev)
		}
		if err := app.Frame(clock.begin(time.Now(), slow)); err != nil {
			return err
		}
		if app.QuitRequested() {
			return quit
		}
		if err := draw(img); err != nil {
			return err
		}
		clock.complete(time.Now())
		drew = true
		return nil
	}, state, workers...)
	finished = err == nil || err == quit
	if err == quit {
		return nil
	}
	return err
}
