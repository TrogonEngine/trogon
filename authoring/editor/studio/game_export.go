package studio

import (
	"context"
	"errors"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/extension"
	"github.com/trogonengine/trogon/foundation/core"
)

func (e *studio) registerExport(app *core.App) error {
	jobs, err := app.NewTaskGroup("studio.exports", nil)
	if err != nil {
		return err
	}
	return e.commands.Register(extension.Command{ID: "studio.game.export", Label: "Export standalone game", Run: func(c extension.Context) error {
		if e.game.exporting {
			return errors.New("a package is already being built")
		}
		if e.shared == nil || e.game.snapshot == nil || c.Document == nil {
			return errors.New("export needs a project snapshot")
		}
		data, err := e.game.snapshot(c.Document.World(), e.shared.Values)
		if err != nil {
			return err
		}
		export := e.game.export
		e.game.exporting = true
		err = jobs.Go("package", func(ctx context.Context) error {
			out, failure := export(ctx, data)
			finish := func() {
				e.game.exporting = false
				if failure != nil {
					e.fail(failure)
				} else {
					e.status = "Exported " + out
				}
				e.redraw()
			}
			// Losing this callback would leave every subsequent export blocked.
			for ctx.Err() == nil {
				err := app.Post(finish)
				if !errors.Is(err, core.ErrDoQueueFull) {
					if errors.Is(err, core.ErrDoQueueClosed) {
						return nil
					}
					return err
				}
				select {
				case <-ctx.Done():
					return nil
				case <-time.After(16 * time.Millisecond):
				}
			}
			return nil
		})
		if err != nil {
			e.game.exporting = false
		}
		return err
	}})
}
