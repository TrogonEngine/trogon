package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"io"
	"io/fs"
	"log/slog"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/trogonengine/trogon/authoring/editor/panels/character"
	"github.com/trogonengine/trogon/authoring/editor/studio/internal/linediff"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/filehistory"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

const (
	historyListed   = 2000    // rows in the list; a search goes through all changes
	historyRollback = 1000    // files in one step
	historyText     = 1 << 20 // bytes of a file that is compared line by line
)

// fileHistory is the history of the project's files, on disk. One goroutine
// owns the log: with a large file the log can be busy for a while, so the UI
// thread only looks at what was posted to it.
type fileHistory struct {
	group *core.TaskGroup // nil: this Studio cannot keep a history
	ops   chan func(*filehistory.Log)
	on    bool
	ready bool // the first copy is complete
	err   error
	rows  []filehistory.Record // all that the log has, newest first
	since time.Time
	busy  bool // a rollback runs
	// What undoes the last rollback, while nothing else has changed.
	undo, undone uint64
	undoIn       string
}

func historyDir(root string) string { return filepath.Join(root, ".engine", "history") }

// openFileHistory goes on with the history of a project that has one.
func (e *studio) openFileHistory(g *core.TaskGroup) {
	e.versions.group = g
	if info, err := os.Stat(historyDir(e.root)); err == nil && info.IsDir() {
		e.keepFiles()
	}
}

// keepFiles starts the history.
func (e *studio) keepFiles() {
	h := &e.versions
	if h.on || h.group == nil {
		return
	}
	ops := make(chan func(*filehistory.Log), 16)
	root, log, app := e.root, e.log, e.view.w.App()
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	*h = fileHistory{group: h.group, on: true, ops: ops}
	post := func(fn func(*fileHistory)) {
		_ = app.Post(func() { // refused when Studio closes
			if h.ops == ops {
				fn(h)
				if e.sheet != nil {
					e.painted = image.Point{}
				}
			}
		})
	}
	if err := h.group.Go("studio file history", func(ctx context.Context) error {
		if err := followFiles(ctx, h.group, root, log, ops, post); err != nil && ctx.Err() == nil {
			log.Warn("studio: the file history stopped", "err", err)
			post(func(h *fileHistory) { *h = fileHistory{group: h.group, err: err} })
		}
		return nil
	}); err != nil {
		*h = fileHistory{group: h.group, err: err}
	}
}

// allChanges lists what the log has, newest first. A search needs all of it.
func allChanges(l *filehistory.Log) ([]filehistory.Record, time.Time, error) {
	rows, _, since, err := l.Before(math.MaxUint64, "", math.MaxInt)
	return rows, since, err
}

func followFiles(ctx context.Context, g *core.TaskGroup, root string, log *slog.Logger, ops <-chan func(*filehistory.Log), post func(func(*fileHistory))) (err error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	l, err := filehistory.Open(root, filehistory.Config{Dir: historyDir(root), Logger: log})
	if errors.Is(err, core.ErrInstanceLocked) {
		return errors.New("another Studio keeps the history of this project")
	}
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, l.Close()) }()
	tell := func() {
		rows, since, err := allChanges(l)
		if err != nil {
			return // the log is closed, or ops finds out
		}
		post(func(h *fileHistory) { h.ready, h.rows, h.since = true, rows, since })
	}
	listed := make(chan struct{})
	broken := make(chan error, 2)
	w := assets.NewWatcher(root, assets.WatchConfig{Log: log}, func(ctx context.Context, paths []string) {
		select {
		case <-listed:
		case <-ctx.Done():
			return
		}
		if err := l.Update(paths); err != nil {
			select {
			case broken <- err:
			default:
			}
			return
		}
		tell()
	})
	ended := make(chan struct{})
	if err := g.Go("studio file watch", func(context.Context) error {
		defer close(ended)
		if err := w.Run(ctx); err != nil {
			broken <- err
		}
		return nil
	}); err != nil {
		return err
	}
	defer func() { cancel(); <-ended }() // before the log closes
	select {
	case <-w.Ready():
	case err := <-broken:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
	if err := l.Scan(ctx); err != nil {
		return err
	}
	close(listed)
	tell()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-broken:
			return err
		case op := <-ops:
			op(l)
			tell()
		}
	}
}

// askLog runs op beside the UI thread, and then done on it.
func askLog[T any](e *studio, op func(*filehistory.Log) (T, error), done func(T, error)) {
	h := &e.versions
	app, ops := e.view.w.App(), h.ops
	select {
	case ops <- func(l *filehistory.Log) {
		v, err := op(l)
		_ = app.Post(func() {
			if h.ops == ops {
				done(v, err)
				e.painted = image.Point{}
			}
		})
	}:
	default:
		var none T
		done(none, errors.New("the file history is busy, try again"))
	}
}

func (e *studio) canShowFiles() error {
	if e.versions.group == nil {
		return errors.New("this Studio cannot keep a file history")
	}
	return e.canSwitchScene()
}

// showFileHistory lists what changed on disk, whoever did it.
func (e *studio) showFileHistory() {
	h := &e.versions
	s := &sheet{name: "files-changed", title: "File history"}
	s.rows = func(query string) []sheetRow {
		s.note, s.foot = "", nil
		s.ask, s.rowHeight, s.paintDetail = "", sheetRowH, nil
		switch {
		case !h.on:
			s.foot = []popupItem{{action{label: "Keep file history", primary: true}, e.keepFiles}, {action{label: "Cancel", key: "Esc"}, e.closeSheet}}
			s.rowHeight = 40
			rows := []sheetRow{
				{heading: true, label: "Keep older versions of every file in this project"},
				{icon: "undo", label: "Go back when a change breaks something"},
				{icon: "copy", label: "Starts with a copy of the project, in .engine/history"},
				{icon: "trash", label: "Uses up to 4 GB. The oldest versions go first"},
			}
			if h.err != nil {
				rows = append(rows, sheetRow{icon: "warning", label: sentence(h.err)})
			}
			return rows
		case !h.ready:
			return []sheetRow{{icon: "refresh", label: "Copying the project", dim: true}}
		}
		s.ask, s.rowHeight, s.paintDetail = "Find a file", 44, paintFileChange
		s.note = "Kept since " + strings.ToLower(when(h.since, time.Now()))
		if h.busy {
			s.note = "Rolling back"
		}
		if e.canUndoRollback() {
			s.foot = []popupItem{{action{icon: "undo", label: "Undo the rollback"}, func() { e.rollBack(h.undo, h.undoIn, true) }}}
		}
		var rows []sheetRow
		day, listed := "", 0
		for _, r := range h.rows {
			if strings.HasSuffix(r.Path, ".meta") || !matches(query, r.Path) {
				continue
			}
			if listed++; listed > historyListed {
				rows = append(rows, sheetRow{icon: "more-options", label: "Older changes are kept but not listed", dim: true})
				break
			}
			if d := dayOf(r.Time, time.Now()); d != day {
				day = d
				rows = append(rows, sheetRow{heading: true, label: d})
			}
			rows = append(rows, sheetRow{id: fmt.Sprint(r.Seq), icon: changeIcon(r.Change), label: path.Base(r.Path), raw: true, note: r.Path, stamp: r.Time.Local().Format("15:04"),
				do:   func() { e.showVersions(r.Path) },
				side: &popupItem{action{icon: "undo", label: "Roll everything back to before"}, func() { e.planRollback(r) }}})
		}
		switch {
		case len(rows) == 0 && query != "":
			return []sheetRow{{icon: "check", label: "No changes of a file with this name", dim: true}}
		case len(rows) == 0:
			return []sheetRow{{icon: "check", label: "No changes yet", dim: true}}
		}
		return rows
	}
	e.showSheet(s)
}

func paintFileChange(p painter, r image.Rectangle, it sheetRow, fg uint32) {
	x, mid := r.Min.X, (r.Min.Y+r.Max.Y)/2
	if it.stamp == "" {
		p.icon(it.icon, x+8, mid, 14, theme.Quiet)
		p.text(image.Rect(x+26, r.Min.Y, r.Max.X, r.Max.Y), it.label, theme.Body, fg, false)
		return
	}
	status, ink := "Edited", uint32(theme.Soft)
	switch it.icon {
	case "add":
		status, ink = "Added", theme.Jade
	case "trash":
		status, ink = "Deleted", theme.Warn
	}
	p.icon(it.icon, x+8, mid, 15, ink)
	p.put(r, it.stamp, theme.Small, theme.Soft, false, alignRight)
	right := p.sceneStatus(r, r.Max.X-64, status, ink)
	p.own().text(image.Rect(x+26, mid-20, right, mid+1), it.label, theme.Body, fg, true)
	dir := path.Dir(it.note)
	if dir == "." {
		dir = p.say("Project folder")
	}
	p.own().text(image.Rect(x+26, mid, right, mid+18), dir, theme.Small, theme.Quiet, false)
}

// canUndoRollback reports whether nothing changed since the last rollback.
func (e *studio) canUndoRollback() bool {
	h := &e.versions
	if h.undone == 0 || h.busy {
		return false
	}
	for _, r := range h.rows {
		if !strings.HasSuffix(r.Path, ".meta") {
			return r.Seq <= h.undone
		}
	}
	return true
}

func changeIcon(change string) string {
	switch change {
	case filehistory.Added:
		return "add"
	case filehistory.Deleted:
		return "trash"
	}
	return "text"
}

func dayOf(t, now time.Time) string {
	t, now = t.Local(), now.Local()
	switch day := t.Format(time.DateOnly); day {
	case now.Format(time.DateOnly):
		return "Today"
	case now.AddDate(0, 0, -1).Format(time.DateOnly):
		return "Yesterday"
	default:
		return day
	}
}

func when(t, now time.Time) string { return dayOf(t, now) + " " + t.Local().Format("15:04") }

func byteText(n int64) string {
	switch {
	case n < 1<<10:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
}

// showVersions lists the versions of one file.
func (e *studio) showVersions(name string) {
	var versions []filehistory.Record
	s := &sheet{name: "versions", title: path.Base(name), note: name, rowHeight: 48, paintDetail: paintRevision, back: e.showFileHistory, foot: []popupItem{{action{label: "Back", key: "Esc"}, e.showFileHistory}}}
	loaded := false
	s.rows = func(string) []sheetRow {
		if !loaded {
			return []sheetRow{{icon: "refresh", label: "Reading the versions", dim: true}}
		}
		var rows []sheetRow
		for i, v := range versions {
			r := sheetRow{id: fmt.Sprint(v.Seq), icon: changeIcon(v.Change), label: when(v.Time, time.Now()), stamp: byteText(v.Size), note: byteText(v.Size), do: func() { e.compareVersion(name, v) }}
			switch {
			case v.Change == filehistory.Deleted:
				r.note, r.off = "", "the file was deleted"
			case !v.Kept:
				r.off = "too large to keep"
			case v.Change == "":
				r.icon, r.note = "flag", "First version  "+byteText(v.Size)
			}
			if i == 0 && v.Change != filehistory.Deleted {
				r.mark, r.note, r.off, r.do = true, "Now  "+byteText(v.Size), "", func() {}
			}
			rows = append(rows, r)
		}
		return rows
	}
	e.showSheet(s)
	askLog(e, func(l *filehistory.Log) ([]filehistory.Record, error) { return l.Versions(name) }, func(v []filehistory.Record, err error) {
		if loaded, versions = true, v; err != nil {
			s.problem = sentence(err)
		}
	})
}

func paintRevision(p painter, r image.Rectangle, it sheetRow, fg uint32) {
	x, mid := r.Min.X, (r.Min.Y+r.Max.Y)/2
	status, ink := "Earlier version", uint32(theme.Soft)
	switch {
	case it.icon == "refresh":
		p.text(r, it.label, theme.Body, theme.Quiet, false)
		return
	case it.mark:
		status, ink = "Current", theme.Jade
	case it.off != "":
		status, ink = sentence(errorText(it.off)), theme.Warn
	case it.icon == "flag":
		status = "First version"
	}
	p.icon(it.icon, x+8, mid, 16, ink)
	p.text(image.Rect(x+26, mid-21, r.Max.X-182, mid+2), it.label, theme.Body, fg, true)
	p.text(image.Rect(x+26, mid, r.Max.X-182, mid+20), it.stamp, theme.Small, theme.Quiet, false)
	if it.open() && !it.mark {
		p.put(image.Rect(x, mid-20, r.Max.X, mid+2), status, theme.Small, ink, true, alignRight)
		p.put(image.Rect(x, mid, r.Max.X, mid+20), "Compare with current", theme.Small, theme.Jade, false, alignRight)
	} else {
		p.put(r, status, theme.Small, ink, true, alignRight)
	}
}

// compared is what a file holds in two versions.
type compared struct {
	then, now         []byte
	thenSize, nowSize int64
	gone              bool // there is no file now
}

// compareVersion shows what changed in a file since a version.
func (e *studio) compareVersion(name string, v filehistory.Record) {
	back := func() { e.showVersions(name) }
	rows := []sheetRow{{icon: "refresh", label: "Reading the versions", dim: true}}
	s := &sheet{name: "compare", title: path.Base(name), note: when(v.Time, time.Now()) + " compared with now", back: back}
	s.rows = func(string) []sheetRow { return rows }
	restore := popupItem{action{icon: "undo", label: "Go back to this version", primary: true}, func() { e.rollBack(v.Seq, name, false) }}
	cancel := popupItem{action{label: "Back", key: "Esc"}, back}
	s.foot = []popupItem{cancel}
	e.showSheet(s)
	root := e.root
	askLog(e, func(l *filehistory.Log) (compared, error) {
		var c compared
		var err error
		if c.then, c.thenSize, err = l.Read(v.Seq, name, historyText); err != nil {
			return c, err
		}
		c.now, c.nowSize, err = readStart(root, name, historyText)
		if errors.Is(err, fs.ErrNotExist) {
			c.gone, err = true, nil
		}
		return c, err
	}, func(c compared, err error) {
		if err != nil {
			rows, s.problem = nil, sentence(err)
			return
		}
		rows = compareRows(c)
		if len(rows) > 0 && rows[0].heading {
			s.paintDetail = paintDiffLine
		}
		s.foot = []popupItem{restore, cancel}
	})
}

// readStart reads the first limit bytes of a file of the project.
func readStart(dir, name string, limit int64) ([]byte, int64, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, 0, err
	}
	defer root.Close()
	f, err := root.Open(filepath.FromSlash(name))
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, 0, err
	}
	data, err := io.ReadAll(io.LimitReader(f, limit))
	return data, info.Size(), err
}

func compareRows(c compared) []sheetRow {
	isText := func(b []byte, size int64) bool {
		return size <= historyText && utf8.Valid(b) && !bytes.ContainsRune(b, 0)
	}
	switch {
	case c.gone:
		return []sheetRow{{icon: "trash", label: "The file is gone now", note: "Then " + byteText(c.thenSize)}}
	case !isText(c.then, c.thenSize) || !isText(c.now, c.nowSize):
		return []sheetRow{
			{icon: "flag", label: "Then", note: byteText(c.thenSize)},
			{icon: "check", label: "Now", note: byteText(c.nowSize)},
			{icon: "help", label: "Only text files up to 1 MB show their lines", dim: true},
		}
	case bytes.Equal(c.then, c.now):
		return []sheetRow{{icon: "check", label: "The same as now", dim: true}}
	}
	rows := []sheetRow{{heading: true, label: "Changes from this version to the current file"}}
	const maxDiffRows = 500
	for _, l := range linediff.Compare(c.then, c.now) {
		if len(rows) > maxDiffRows {
			rows = append(rows, sheetRow{icon: "more-options", label: "More lines changed", dim: true})
			break
		}
		r := sheetRow{id: fmt.Sprint(len(rows)), label: strings.ReplaceAll(l.Text, "\t", "    "), raw: true}
		switch l.Kind {
		case '-':
			r.icon = "minus"
		case '+':
			r.icon = "add"
		case 0:
			r.icon, r.label, r.dim = "more-options", "", true
		default:
			r.dim = true
		}
		rows = append(rows, r)
	}
	return rows
}

// The sign and the column label distinguish additions and removals even
// without colour. Keep user text, including whitespace, out of translation.
func paintDiffLine(p painter, r image.Rectangle, it sheetRow, fg uint32) {
	x, mid := r.Min.X, (r.Min.Y+r.Max.Y)/2
	var status string
	var ink, background uint32
	switch it.icon {
	case "minus":
		status, ink, background = "Before", theme.Danger, theme.Coal
	case "add":
		status, ink, background = "Now", theme.Jade, theme.Selected
	case "more-options":
		p.icon(it.icon, x+8, mid, 14, theme.Quiet)
	}
	if status != "" {
		p.fill(image.Rect(x-8, r.Min.Y, r.Max.X+8, r.Max.Y), background)
		p.fill(image.Rect(x-8, r.Min.Y, x-5, r.Max.Y), ink)
		p.icon(it.icon, x+8, mid, 15, ink)
		p.put(image.Rect(r.Max.X-80, r.Min.Y, r.Max.X, r.Max.Y), status, theme.Small, ink, true, alignRight)
		fg = theme.Bright
	}
	p.named(it.raw).text(image.Rect(x+32, r.Min.Y, r.Max.X-90, r.Max.Y), it.label, theme.Body, fg, false)
}

// planRollback shows what going back to before r would change.
func (e *studio) planRollback(r filehistory.Record) {
	seq := r.Seq - 1
	var plan []filehistory.Record
	loaded := false
	cancel := popupItem{action{label: "Cancel", key: "Esc"}, e.showFileHistory}
	s := &sheet{name: "rollback", title: "Roll everything back?", note: "As before " + path.Base(r.Path) + " changed, " + strings.ToLower(when(r.Time, time.Now())), back: e.showFileHistory, foot: []popupItem{cancel}}
	s.rows = func(string) []sheetRow {
		if !loaded {
			return []sheetRow{{icon: "refresh", label: "Comparing the files", dim: true}}
		}
		if len(plan) == 0 && s.problem == "" {
			return []sheetRow{{icon: "check", label: "The files are already like that", dim: true}}
		}
		var rows []sheetRow
		for _, p := range plan {
			note := "goes back"
			switch p.Change {
			case filehistory.Added:
				note = "comes back"
			case filehistory.Deleted:
				note = "is deleted"
			}
			rows = append(rows, sheetRow{id: p.Path, icon: changeIcon(p.Change), label: p.Path, raw: true, note: note, do: func() {}})
		}
		return rows
	}
	e.showSheet(s)
	askLog(e, func(l *filehistory.Log) ([]filehistory.Record, error) {
		return l.Restore(seq, "", historyRollback, true)
	}, func(p []filehistory.Record, err error) {
		loaded, plan = true, p
		if err != nil {
			s.problem = sentence(err)
		} else if len(p) > 0 {
			s.foot = []popupItem{{action{icon: "undo", label: "Roll back " + plural(len(p), "file"), primary: true}, func() { e.rollBack(seq, "", false) }}, cancel}
		}
	})
}

// canRollBack reports why the files cannot change under Studio now.
func (e *studio) canRollBack() error {
	switch {
	case e.versions.busy:
		return errors.New("wait for the other rollback")
	case !e.versions.ready:
		return errors.New("the file history is not ready")
	case e.unsaved():
		return errors.New("save or undo your changes first")
	case e.assetsBusy():
		return errors.New("wait until the files are moved")
	case e.char.draft != nil || e.char.reimport != nil || e.char.machine != nil:
		return errors.New("finish in the Character view first")
	}
	if s := e.design.s; s != nil {
		if _, editing := s.LookDraft(); editing {
			return errors.New("finish editing the look first")
		}
	}
	return e.canSwitchScene()
}

// staysOpen refuses to delete a file that a view shows.
func (e *studio) staysOpen(plan []filehistory.Record) error {
	for _, r := range plan {
		if r.Change != filehistory.Deleted {
			continue
		}
		if s := e.openedScene(r.Path); s != nil || e.design.s != nil && filepath.ToSlash(e.design.s.Path()) == r.Path || e.char.ed != nil && filepath.ToSlash(e.char.ed.Path()) == r.Path {
			return fmt.Errorf("%s did not exist then. Close it first", r.Path)
		}
	}
	return nil
}

func (e *studio) openedScene(name string) *project.Scene {
	i := slices.IndexFunc(e.open, func(s *project.Scene) bool { return path.Clean(filepath.ToSlash(s.Path)) == name })
	if i < 0 {
		return nil
	}
	return e.open[i]
}

// rollBack gives the files in dir, or all, the state after change seq and
// shows them in the open views.
func (e *studio) rollBack(seq uint64, dir string, undo bool) {
	h, s := &e.versions, e.sheet
	fail := func(err error) {
		if e.sheet == s && s != nil {
			s.problem = sentence(err)
		} else {
			e.fail(err)
		}
	}
	if err := e.canRollBack(); err != nil {
		fail(err)
		return
	}
	e.waitSave()
	h.busy = true
	askLog(e, func(l *filehistory.Log) ([]filehistory.Record, error) {
		return l.Restore(seq, dir, historyRollback, true)
	}, func(plan []filehistory.Record, err error) {
		h.busy = false // for canRollBack
		if err = errors.Join(err, e.canRollBack()); err == nil {
			err = e.staysOpen(plan)
		}
		if err != nil {
			fail(err)
			return
		}
		h.busy = true
		askLog(e, func(l *filehistory.Log) ([]filehistory.Record, error) {
			return l.Restore(seq, dir, historyRollback, false)
		}, func(done []filehistory.Record, err error) {
			h.busy = false
			if len(done) > 0 {
				h.undo, h.undone, h.undoIn = done[0].Seq-1, done[len(done)-1].Seq, dir
			}
			if undo {
				h.undone = 0
			}
			err = errors.Join(err, e.reread(done))
			if err != nil {
				e.closeSheet()
				e.fail(err)
				e.redraw()
				return
			}
			e.status = "Rolled back    /    " + plural(len(done), "file")
			if len(done) == 1 {
				e.status = "Rolled back    /    " + done[0].Path
			}
			if undo {
				e.status = "The rollback is undone"
			}
			if e.sheet == s && e.conflict == nil {
				e.showFileHistory()
			}
			e.redraw()
		})
	})
}

// reread loads the changed files that a view shows. The assets library
// follows the disk by itself.
func (e *studio) reread(changed []filehistory.Record) error {
	var errs []error
	// Any open scene can show a prefab, also through another prefab.
	prefabs := slices.ContainsFunc(changed, func(r filehistory.Record) bool {
		return path.Ext(strings.TrimSuffix(r.Path, ".meta")) == ".prefab"
	})
	for _, s := range e.open {
		name := path.Clean(filepath.ToSlash(s.Path))
		if !prefabs && !slices.ContainsFunc(changed, func(r filehistory.Record) bool { return r.Path == name }) {
			continue
		}
		data, err := os.ReadFile(s.Document.Source().Path)
		if err == nil {
			err = s.Document.InspectExternal(sha256.Sum256(data))
		}
		if c, ok := errors.AsType[*document.Conflict](err); ok {
			e.closeSheet()
			e.ask(c) // the scene was edited meanwhile
		} else if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
		}
	}
	for _, r := range changed {
		if r.Change == filehistory.Deleted {
			continue
		}
		if e.design.s != nil && filepath.ToSlash(e.design.s.Path()) == r.Path {
			errs = append(errs, e.reloadScreen())
		}
		if e.char.ed != nil && filepath.ToSlash(e.char.ed.Path()) == r.Path {
			errs = append(errs, e.reloadCharacter())
		}
	}
	e.refresh(e.current().id)
	return errors.Join(errs...)
}

func (e *studio) reloadScreen() error {
	d := &e.design
	if d.s.Edited() {
		return fmt.Errorf("%s was edited meanwhile. Saving shows the difference", d.s.Path())
	}
	name, device := d.s.Path(), d.s.Device()
	err := d.s.Close()
	if d.editor != nil {
		d.editor.Close()
	}
	d.s, d.editor, d.held, d.dirty = nil, nil, 0, false
	next, openErr := e.loadScreen(e.view.w.App(), name)
	if err = errors.Join(err, openErr); err != nil {
		if d.on, e.screenPath = false, ""; next != nil {
			d.s, e.screenPath = next, name
		}
		return fmt.Errorf("%s: %w", name, err)
	}
	next.SetDevice(device)
	if d.s = next; d.on {
		e.enterScreen()
	}
	return nil
}

func (e *studio) reloadCharacter() error {
	c := &e.char
	if c.ed.Dirty() {
		return fmt.Errorf("%s was edited meanwhile. Saving shows the difference", c.ed.Path())
	}
	name, on := c.ed.Path(), c.on
	err := errors.Join(c.closeSpeech(), e.closeStage(), c.ed.Close())
	ed, openErr := character.Open(e.view.w.App(), e.root, name, document.Recovery{Replay: true})
	if openErr != nil {
		*c, e.charPath = characterView{}, ""
		return fmt.Errorf("%s: %w", name, errors.Join(err, openErr))
	}
	*c = characterView{ed: ed, pick: map[string]int{}, on: on}
	if e.staged {
		c.stage = newStage()
		if on {
			e.enterStage()
		}
	}
	return err
}
