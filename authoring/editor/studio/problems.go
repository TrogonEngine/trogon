package studio

import (
	"context"
	"errors"
	"fmt"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/authoring/editor/internal/gamepreview"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core"
	contract "github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
)

// A problem is something that is wrong until somebody does something about
// it. Studio finds most of them by looking, so they go away by themselves
// once they are fixed. The others are errors that happened: they stay until
// they are dismissed, or fixed if Studio can tell.
type problem struct {
	key    string // tells it from the others
	where  string // an object, a file or a line of code
	text   string
	label  bool // where is a Studio label, not an object or file name
	raw    bool // compiler or script diagnostic
	warn   bool
	open   func()      // goes to where it is; nil for nowhere
	source func()      // opens the associated script without editing the scene
	event  bool        // it happened, so it can be dismissed
	fixed  func() bool // of an event; nil if Studio cannot tell
	fix    func()      // what the Fix button does; nil without one
	how    string      // the same in words
}

const (
	maxEvents   = 50
	maxProblems = 500
	scanEvery   = 300 * time.Millisecond
)

type problems struct {
	events   []problem // the newest last
	live     []problem
	game     []problem // of the last Go build or run
	assets   []problem // of the last bake, from a background job
	gameSaid string    // the problem that game comes from

	seen           problemStamp
	scanned        time.Time
	controllers    map[string]controllerCheck
	checkedScripts time.Time
	stale          atomic.Bool // an asset changed
	pending        bool        // some assets still load
	checking       bool        // the job runs
	listens        bool
	scope          contract.ScopeID
	held           map[uuid.UUID]*heldAsset
	compiling      bool   // the Go preview builds
	reports        int    // of the asset library
	building       uint64 // the log's line count when the build began
	// openFile shows a line of code in another program; tests replace it.
	openFile func(path string, line int) error
}

type heldAsset struct {
	h    contract.Handle
	used bool
}

// problemStamp is what the live problems come from.
type problemStamp struct {
	scene    *project.Scene
	revision uint64
	flat     bool
	code     string
	graph    *graphPanel
	issue    string
	journal  string
	assets   int
}

// refusal reports an answer to what the user just tried, such as "select an
// object first". It is one plain sentence; an error with a cause behind it,
// or with a type of its own, is a fault.
func refusal(err error) bool {
	if _, many := err.(interface{ Unwrap() []error }); many || errors.Unwrap(err) != nil {
		return false
	}
	t := reflect.TypeOf(err)
	return t.Kind() == reflect.Pointer && t.Elem().Name() == "errorString" || t == reflect.TypeFor[errorText]()
}

// note keeps an error that happened. Refusals only show in the status bar.
func (e *studio) note(err error) {
	if refusal(err) {
		return
	}
	if failure, ok := errors.AsType[*project.ScriptLoadError](err); ok && e.scene != nil && e.play == nil {
		e.scriptLoadFailed(failure)
		return
	}
	e.happened(problem{key: "event/" + err.Error(), text: sentence(err)})
}

func (e *studio) happened(p problem) {
	p.event = true
	if p.open == nil {
		p.open = e.mentioned(p.text)
	}
	o := &e.out
	o.events = slices.DeleteFunc(o.events, func(old problem) bool { return old.key == p.key })
	o.events = append(o.events, p)
	if n := len(o.events) - maxEvents; n > 0 {
		o.events = slices.Delete(o.events, 0, n)
	}
	o.log.add(logError, "Studio", p.text)
	e.painted = image.Point{}
}

// saveFailed is fail for a save: the problem ends once all is saved.
func (e *studio) saveFailed(err error) {
	e.fail(err)
	if n := len(e.out.events); n > 0 && !refusal(err) {
		e.out.events[n-1].fixed = func() bool { return !e.unsaved() }
	}
}

// assetsFailed is fail for the asset library: the next report tells again.
func (e *studio) assetsFailed(err error) {
	e.fail(err)
	if n := len(e.out.events); n > 0 && !refusal(err) {
		at := e.out.reports
		e.out.events[n-1].fixed = func() bool { return e.out.reports > at }
	}
}

// playFailed keeps why Play ended until Play starts again.
func (e *studio) playFailed(err error) {
	cause, _, _ := strings.Cut(err.Error(), "\n")
	e.happened(problem{key: "play", where: "Play", label: true, text: sentence(errorText(cause))})
}

func (e *studio) dismiss(key string) {
	o := &e.out
	same := func(p problem) bool { return p.key == key }
	o.events, o.game = slices.DeleteFunc(o.events, same), slices.DeleteFunc(o.game, same)
	if e.status == e.failed {
		e.status = ""
	}
	e.painted = image.Point{}
}

// notice is the error the status bar keeps showing.
func (e *studio) notice() (problem, bool) {
	if n := len(e.out.events); n > 0 {
		return e.out.events[n-1], true
	}
	if len(e.out.game) > 0 && e.game.host == nil {
		return e.out.game[0], true
	}
	return problem{}, false
}

// problems lists all of them, what happened last first, warnings last.
func (e *studio) problems() []problem {
	o := &e.out
	list := slices.Clone(o.events)
	slices.Reverse(list)
	list = slices.Concat(list, o.game, o.live, o.assets)
	slices.SortStableFunc(list, func(a, b problem) int {
		switch {
		case a.warn == b.warn:
			return 0
		case a.warn:
			return 1
		}
		return -1
	})
	return list[:min(len(list), maxProblems)]
}

var anyID = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

// mentioned leads to the first object of the scene whose ID stands in text.
func (e *studio) mentioned(text string) func() {
	if e.scene == nil {
		return nil
	}
	st, ok := world.StoreOf(e.scene.Document.World())
	if !ok {
		return nil
	}
	for _, s := range anyID.FindAllString(text, 8) {
		if id, err := uuid.Parse(s); err == nil {
			if _, ok := st.Lookup(id); ok {
				return e.toObject(id)
			}
		}
	}
	return nil
}

// toObject selects an object of the scene that is in front now.
func (e *studio) toObject(id uuid.UUID) func() {
	scene := e.scene
	return func() {
		if e.scene != scene {
			if err := e.openScene(scene.Path); err != nil {
				e.fail(err)
				return
			}
		}
		if e.viewIndex() >= 2 {
			if e.show(0); e.viewIndex() >= 2 {
				return // the view says why it stays
			}
		}
		i := e.at(id)
		if i < 0 {
			e.fail(errors.New("that object is not in this view"))
			return
		}
		e.pick(i, false)
		e.tree.reveal = true
		e.frame()
		e.status = "Selected    /    " + e.current().name
		e.remember()
	}
}

// toAsset opens the assets with the file selected. path starts at the project.
func (e *studio) toAsset(path string) func() {
	return func() {
		switch {
		case e.play != nil || e.game.host != nil:
			e.fail(errors.New("stop Play first"))
			return
		case e.viewIndex() >= 2:
			if e.show(0); e.viewIndex() >= 2 {
				return
			}
		}
		e.openAssetPanel()
		if ui := e.assetPanel; ui != nil {
			ui.show(path)
		}
	}
}

// toCode opens a source file in the program the system has for it.
func (e *studio) toCode(path string, line int) func() {
	return func() {
		open := e.out.openFile
		if open == nil {
			open = openCode
		}
		if err := open(path, line); err != nil {
			e.fail(fmt.Errorf("open %s: %w", filepath.Base(path), err))
			return
		}
		e.status = fmt.Sprintf("Opened %s    /    Line %d", filepath.Base(path), line)
	}
}

func openCode(path string, _ int) error {
	if info, err := os.Stat(path); err != nil {
		return err
	} else if !info.Mode().IsRegular() || (filepath.Ext(path) != ".go" && filepath.Ext(path) != ".tmod") {
		return errors.New("choose a Go or .tmod source file")
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", path)
	case "darwin":
		cmd = exec.Command("open", "-t", path)
	default:
		cmd = exec.Command("xdg-open", path)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

// sourceLine is an error as the Go tool writes it: file, line, column, text.
var sourceLine = regexp.MustCompile(`^(\S[^:]*\.go):(\d+)(?::\d+)?: (.+)$`)

// stackLine is a place in the stack that a crash prints.
var stackLine = regexp.MustCompile(`^\s*(/[^:]+\.go|[A-Za-z]:[^:]+\.go):(\d+)`)

func (e *studio) codeProblem(dir, line string) (problem, bool) {
	m := sourceLine.FindStringSubmatch(strings.TrimSpace(line))
	if m == nil {
		return problem{}, false
	}
	path := m[1]
	n, _ := strconv.Atoi(m[2])
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	return problem{key: "code/" + line, where: filepath.Base(path) + ":" + m[2], text: m[3], raw: true, open: e.toCode(path, n)}, true
}

// noteGame follows the Go preview. Its problems stay after Stop, until a
// build or a run goes well.
func (e *studio) noteGame(s gamepreview.Status) {
	o := &e.out
	if s.Building && !o.compiling {
		o.log.mu.Lock()
		o.building = o.log.added
		o.log.mu.Unlock()
	}
	o.compiling = s.Building
	switch {
	case s.Building:
		return
	case s.Problem == "":
		o.gameSaid = ""
		if len(o.game) > 0 {
			o.game = nil
			e.painted = image.Point{}
		}
		return
	case s.Problem == o.gameSaid:
		return
	}
	var list []problem
	lines, _ := o.log.find(logError, "")
	crash := -1
	for i, l := range lines {
		if l.n <= o.building {
			continue
		}
		if l.from == "Build" {
			if p, ok := e.codeProblem(e.game.dir, l.text); ok {
				list = append(list, p)
			}
		} else if l.from == "Game" && (crash < 0 || startsCrash(l.text) && !startsCrash(lines[crash].text)) {
			crash = i
		}
	}
	if len(list) == 0 {
		p := problem{where: "Go preview", label: true, text: sentence(errorText(s.Problem))}
		if crash >= 0 {
			p.text, p.raw = lines[crash].text, true
			for _, l := range lines[crash:] {
				if m := stackLine.FindStringSubmatch(l.text); m != nil && !strings.Contains(m[1], "/src/runtime/") {
					n, _ := strconv.Atoi(m[2])
					p.where, p.open, p.label = filepath.Base(m[1])+":"+m[2], e.toCode(m[1], n), false
					break
				}
			}
		}
		list = append(list, p)
	}
	for i := range list {
		list[i].event = true
		list[i].key = fmt.Sprintf("game/%d/%s", i, list[i].text)
	}
	o.game, o.gameSaid = list, s.Problem
	e.painted = image.Point{}
}

// gameStatus says what the Go preview does. The first thing a game wrote
// says little about why it stopped, so a problem that was found goes first.
func (e *studio) gameStatus(s gamepreview.Status) string {
	if s.Problem == "" || len(e.out.game) == 0 || e.out.game[0].open == nil {
		return s.String()
	}
	what := "Build failed"
	switch {
	case strings.HasPrefix(s.Problem, "game stopped"):
		what = "Game stopped"
	case s.PID != 0:
		what = "Build failed, the last one goes on"
	}
	return what + "    /    " + e.out.game[0].where + "    /    " + e.out.game[0].text
}

// pollProblems looks for problems again after something they depend on
// changed. It paints only when the list is another one.
func (e *studio) pollProblems(now time.Time) {
	o := &e.out
	if n := len(o.events); n > 0 {
		o.events = slices.DeleteFunc(o.events, func(p problem) bool { return p.fixed != nil && p.fixed() })
		if len(o.events) != n {
			e.painted = image.Point{}
		}
	}
	// A running copy is not what gets fixed. A drag changes the scene with
	// every move of the pointer.
	if e.scene == nil || e.play != nil || e.game.host != nil || e.drag != nil || now.Sub(o.scanned) < scanEvery {
		return
	}
	stamp := e.problemStamp()
	if stamp == o.seen && !o.pending && !o.stale.Load() && !e.scriptsChanged(now) {
		return
	}
	changed := o.stale.Swap(false)
	if stamp.scene != o.seen.scene {
		changed = true
	}
	o.seen, o.scanned = stamp, now
	live := e.scanProblems()
	if !slices.EqualFunc(live, o.live, func(a, b problem) bool { return a.key == b.key && a.text == b.text && a.where == b.where }) {
		e.painted = image.Point{}
	}
	o.live = live
	if changed {
		e.checkAssets()
	}
}

func (e *studio) problemStamp() problemStamp {
	s := problemStamp{scene: e.scene, revision: e.scene.Document.Revision(), flat: e.flat, graph: e.graph}
	if e.program != nil {
		if err := e.program.problem; err != nil {
			s.code = err.Error()
		}
	}
	if g := e.graph; g != nil {
		if s.issue = g.problem; g.issue != nil {
			s.issue = g.issue.Error()
		}
	}
	if err := e.journalFailure(); err != nil {
		s.journal = err.Error()
	}
	if e.library != nil {
		s.assets = len(e.library.items)
	}
	return s
}

func (e *studio) scanProblems() []problem {
	o := &e.out
	var list []problem
	if s := o.seen.journal; s != "" {
		list = append(list, problem{key: "journal", where: "Recovery file", label: true, text: "Edits are not recorded, Studio tries again. " + sentence(errorText(s))})
	}
	if code := o.seen.code; code != "" {
		n := len(list)
		for _, line := range strings.Split(code, "\n") {
			if p, ok := e.codeProblem(e.program.dir, strings.TrimPrefix(line, "Go build: ")); ok {
				list = append(list, p)
			}
		}
		if len(list) == n {
			list = append(list, problem{key: "code", where: "Go code", label: true, raw: true, text: code})
		}
	}
	if o.seen.issue != "" {
		list = append(list, problem{key: "graph", where: "Graph", label: true, text: sentence(errorText(o.seen.issue)), open: e.selectIssue})
	}
	return append(append(list, e.sceneProblems()...), e.commonProblems()...)
}

// reference is a field that holds the ID of an object or an asset.
type reference struct {
	ct    *world.ComponentType
	field core.FieldSchema
	asset string // its kind, or empty for an object
}

func (e *studio) sceneProblems() []problem {
	st, ok := world.StoreOf(e.scene.Document.World())
	if !ok {
		return nil
	}
	var refs []reference
	for i := range st.Types().Len() {
		ct := st.Types().At(i)
		for _, f := range ct.Schema().Fields {
			kind, asset := strings.CutPrefix(f.Reference, "asset:")
			if f.Class != core.Authored || !asset && f.Reference != "entity" || f.Kind != core.KindUUID && f.Element != core.KindUUID {
				continue
			}
			if !asset {
				kind = ""
			}
			refs = append(refs, reference{ct, f, kind})
		}
	}
	_, rules := st.Types().ByID(gameplay.GraphComponentID)
	_, scripts := st.Types().ByID(gameplay.ScriptComponentID)
	o := &e.out
	var controllers map[string]controllerCheck
	o.pending = false
	for _, a := range o.held {
		a.used = false
	}
	var list []problem
	name := func(obj world.Entity, id uuid.UUID) string {
		if n, ok := st.Get(obj, world.NameComponentID).(*world.Name); ok && n.Text.String() != "" {
			return n.Text.String()
		}
		return id.String()[28:]
	}
	for i := range st.Len() {
		if len(list) >= maxProblems {
			break
		}
		obj := st.At(i)
		id := st.ID(obj)
		add := func(key, text string, warn bool) {
			list = append(list, problem{key: id.String() + "/" + key, where: name(obj, id), text: text, warn: warn, open: e.toObject(id)})
		}
		if scripts {
			if link, ok := st.Get(obj, gameplay.ScriptComponentID).(*gameplay.Script); ok {
				file := link.File.String()
				if controllers == nil {
					controllers = make(map[string]controllerCheck)
				}
				check, seen := controllers[file]
				if !seen {
					check = e.checkController(file, o.controllers[file])
					controllers[file] = check
				}
				if !st.Has(obj, world.TransformComponentID) {
					add("script/transform", "An entity script needs a transform.", false)
				}
				if check.err != nil {
					add("script", check.err.Error(), false)
					list[len(list)-1].raw = true
					if check.readable {
						list[len(list)-1].source = e.openController(file, check.err)
					}
				}
			}
		}
		for _, r := range refs {
			if !st.Has(obj, r.ct.ID()) {
				continue
			}
			v, ok := r.ct.GetField(st.Get(obj, r.ct.ID()), r.field.ID)
			if !ok {
				continue
			}
			values := []core.Value{v}
			if r.field.Kind == core.KindArray {
				values = values[:0]
				for k := range v.Array().Len() {
					values = append(values, v.Array().At(k))
				}
			}
			for k, v := range values {
				target := v.UUID()
				if target == (uuid.UUID{}) {
					continue
				}
				key := fmt.Sprintf("%s/%d/%d", r.ct.Name(), r.field.ID, k)
				if r.asset == "" {
					if _, ok := st.Lookup(target); !ok {
						add(key, fmt.Sprintf("%s points to an object that is gone.", fieldTitle(r.ct, r.field)), false)
						if r.field.Kind == core.KindUUID {
							list[len(list)-1].how, list[len(list)-1].fix = "Clear the link", e.clearLink(id, r)
						}
					}
				} else if err := e.assetError(target); err != nil {
					text := fmt.Sprintf("The %s is missing.", strings.ReplaceAll(r.asset, "_", " "))
					if !errors.Is(err, contract.ErrNotFound) {
						text = fmt.Sprintf("The %s did not load. %s", strings.ReplaceAll(r.asset, "_", " "), sentence(err))
					}
					add(key, text, false)
				}
			}
		}
		if rules {
			if g, ok := st.Get(obj, gameplay.GraphComponentID).(*gameplay.Graph); ok {
				lines, err := gameplay.Rules(g.Nodes)
				if err == nil {
					_, _, err = gameplay.CompileMapped(lines)
				}
				if err != nil {
					add("rules", "The rules do not work. "+sentence(err), false)
				}
			}
		}
	}
	o.controllers, o.checkedScripts = controllers, o.scanned
	if e.flat && e.layout == nil {
		for _, n := range e.nodes {
			if n.role == map2d.Unsupported {
				list = append(list, problem{key: n.id.String() + "/2d", where: n.name, text: "The 2D map cannot use this collider.", warn: true, open: e.toObject(n.id)})
			}
		}
	}
	for g, a := range o.held {
		if !a.used {
			_ = e.view.meshes.reg.Release(o.scope, a.h)
			delete(o.held, g)
		}
	}
	return list
}

// assetError is why an asset cannot be used, or nil while it loads.
func (e *studio) assetError(g uuid.UUID) error {
	reg, o := e.view.meshes.reg, &e.out
	if reg == nil {
		return nil // nothing here loads assets
	}
	if !o.listens {
		var err error
		if o.scope, err = reg.NewScope("studio.problems"); err != nil {
			return nil
		}
		o.held, o.listens = map[uuid.UUID]*heldAsset{}, true
		reg.Subscribe(func(contract.Event) { o.stale.Store(true) })
	}
	a := o.held[g]
	if a == nil {
		h, err := reg.Request(o.scope, contract.GUID(g), contract.KindInvalid)
		if err != nil {
			return err
		}
		a = &heldAsset{h: h}
		o.held[g] = a
	}
	a.used = true
	s := reg.Status(a.h)
	switch {
	case s.Err != nil:
		return s.Err
	case s.State != contract.StateReady:
		o.pending = o.pending || s.State != contract.StateFailed
	}
	return nil
}

// checkAssets asks the baker what went wrong, in the background: a bake may
// hold the file it is asked about.
func (e *studio) checkAssets() {
	l, o := e.library, &e.out
	if l == nil || l.baker == nil || l.group == nil || e.view.w == nil {
		return
	}
	if o.checking {
		o.stale.Store(true) // the answer on its way may be too old
		return
	}
	post := e.view.w.App().Post
	if err := l.group.Go("problems", func(ctx context.Context) error {
		// Opening a library only scans source names. Bake unused files once
		// here, off the app thread. Later changes go through the watcher.
		// Diagnostics below reports each failure on its own row.
		l.initialBake.Do(func() { _ = l.baker.BakeAll(ctx) })
		diags, found := l.baker.Diagnostics(), l.baker.Problems()
		if ctx.Err() != nil {
			return nil
		}
		return post(func() { o.checking = false; e.assetProblems(diags, found) })
	}); err == nil {
		o.checking = true
	}
}

func (e *studio) assetProblems(diags []bake.Diagnostic, found []bake.Problem) {
	var list []problem
	add := func(path, text string, warn bool) {
		path = "assets/" + path
		file := strings.TrimSuffix(path, bake.MetaExt)
		list = append(list, problem{key: "asset/" + path + "/" + text, where: filepath.Base(path), text: sentence(errorText(text)), warn: warn, open: e.toAsset(file)})
	}
	for _, d := range diags {
		add(d.Path, d.Reason, d.Severity != "error")
	}
	for _, p := range found {
		add(p.Path, p.Msg, true)
	}
	if !slices.EqualFunc(list, e.out.assets, func(a, b problem) bool { return a.key == b.key }) {
		e.painted = image.Point{}
	}
	e.out.assets = list
}
