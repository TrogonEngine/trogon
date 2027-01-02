package studio

import (
	"context"
	"image"
	"io"
	"slices"

	"github.com/trogonengine/trogon/authoring/editor/studioext"
)

type extensionBuild func(context.Context, string, []studioext.Source, io.Writer) (studioext.Installation, error)

// Keep the linker off the Studio thread. A late completion after Cancel or a
// project switch must never replace the active sheet or launch an executable.
func (d *extensionManager) startBuild(build extensionBuild) {
	e := d.e
	if err := e.canManageExtensions(); err != nil {
		e.sheet.problem = sentence(err)
		return
	}
	cache, sources := e.extensions.Cache, slices.Clone(d.next)
	app, jobs := e.view.w.App(), e.buildJobs()
	ctx, cancel := context.WithCancel(jobs.Context())
	log := e.out.log.writer("Build")
	s := &sheet{name: "extension-building", title: "Building Studio", note: "Building a separate executable. The running version stays available.", back: d.show, dismiss: d.show, leavePreview: cancel}
	s.rows = func(string) []sheetRow { return []sheetRow{{label: "Cancel build", key: "Esc", do: d.show}} }
	err := jobs.Go("extension build", func(context.Context) error {
		result, err := build(ctx, cache, sources, log)
		postUntil(ctx, app, func() {
			if e.sheet != s || ctx.Err() != nil {
				return
			}
			if err == nil {
				d.ready(result, d.show)
			} else {
				s.title = "Studio build failed"
				s.note = "Your running Studio and previously installed builds are unchanged."
				rows := textRows(err.Error())
				rows = append(rows, sheetRow{label: "Back to plugins", do: d.show}, sheetRow{label: "Show build log", do: func() {
					e.closeSheet()
					if e.out.tab != logTab {
						e.openOutput(logTab)
					}
				}})
				s.rows = func(string) []sheetRow { return rows }
				s.stale = true
			}
			e.painted = image.Point{}
		})
		return nil
	})
	if err != nil {
		cancel()
		e.sheet.problem = sentence(err)
		return
	}
	e.showSheet(s)
	if e.sheet != s {
		cancel()
	}
}
