package studio

import (
	"context"
	"fmt"
	"image"
	"slices"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/studioext"
)

// A watch lasts for one change in this window. It is never read from project
// files, persisted in settings or passed to the replacement process.
type extensionReload struct {
	cancel context.CancelFunc
	ready  *studioext.Installation
	quiet  time.Time
}

func (d *extensionManager) confirmWatch() {
	s := &sheet{name: "extension-watch", title: "Reload on next change", width: 760, back: d.show, dismiss: d.show, note: "Trust these plugins to run with Studio’s access."}
	rows := textRows("After the next local Go edit, Studio will rebuild and reopen once. Reopening waits for saved documents, stopped Play and an idle editor. Use Manage Go extensions to cancel.")
	rows = append(rows, sourceRows(d.next)...)
	s.rows = func(string) []sheetRow { return rows }
	s.foot = []popupItem{
		{action{label: "Watch and reopen", primary: true}, func() {
			if err := d.e.watchExtensions(studioext.RebuildOnChange); err != nil {
				s.problem = sentence(err)
				return
			}
			d.e.closeSheet()
		}},
		{action{label: "Cancel"}, d.show},
	}
	d.e.showSheet(s)
}

func (d *extensionManager) watching() {
	e := d.e
	s := &sheet{name: "extension-watching", title: "Watching local plugins", note: "Reopening waits for a saved, idle session."}
	s.rows = func(string) []sheetRow {
		return []sheetRow{
			{label: "Stop automatic reload", do: func() { e.stopExtensionReload(); d.show() }},
			{label: "Keep watching", do: e.closeSheet},
		}
	}
	e.showSheet(s)
}

func (e *studio) watchExtensions(build extensionBuild) error {
	if err := e.canManageExtensions(); err != nil {
		return err
	}
	cache, sources := e.extensions.Cache, slices.Clone(e.extensions.Sources)
	jobs, app := e.buildJobs(), e.view.w.App()
	ctx, cancel := context.WithCancel(jobs.Context())
	w := &extensionReload{cancel: cancel}
	log := e.out.log.writer("Build")
	if err := jobs.Go("watch Go plugins", func(context.Context) error {
		b, err := build(ctx, cache, sources, log)
		postUntil(ctx, app, func() {
			if e.extensionReload != w {
				return
			}
			e.painted = image.Point{}
			if err != nil {
				e.stopExtensionReload()
				e.fail(fmt.Errorf("plugin reload stopped: %w", err))
				return
			}
			w.ready = &b
			e.status = "Studio will reopen when idle. Save pending changes or cancel in Manage Go extensions."
		})
		return nil
	}); err != nil {
		cancel()
		return err
	}
	e.stopExtensionReload()
	e.extensionReload = w
	e.status = "Watching local plugins for one change. Cancel in Manage Go extensions."
	return nil
}

func (e *studio) stopExtensionReload() {
	if w := e.extensionReload; w != nil {
		w.cancel()
		e.extensionReload = nil
		e.status = "Stopped plugin reload"
	}
}

func (e *studio) tryExtensionReload(now time.Time, input bool) {
	w := e.extensionReload
	if w == nil || w.ready == nil {
		return
	}
	if input || e.busy() || e.projectChanged() || e.unsaved() || e.canManageExtensions() != nil || w.quiet.IsZero() {
		w.quiet = now
		return
	}
	if now.Sub(w.quiet) < 3*time.Second {
		return
	}
	e.stopExtensionReload()
	if err := e.switchExtensions(*w.ready); err != nil {
		e.fail(fmt.Errorf("plugin reload stopped: %w", err))
		e.painted = image.Point{}
	}
}
