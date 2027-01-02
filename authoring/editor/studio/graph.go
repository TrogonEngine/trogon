package studio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/authoring/editor/design/procgraph"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/procedural/graphfile"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// graphWidth is the width of the graph panel between the viewport and the
// inspector, shown when the scene in front has a graph.
const graphWidth = 250

// graphPanel is the procedural graph a scene attaches (see procgraph). The
// generator's last good run is the preview: instances shown in the
// hierarchy and viewport but not part of the scene until a bake. Hand
// edits of preview instances are scene edits of the host's overrides.
type graphPanel struct {
	host      uuid.UUID
	source    string
	seed      uint64
	file      *procgraph.File // as last read
	gen       *procgraph.Generator
	issue     *procgraph.Issue // first problem of file
	problem   string           // why the graph could not be read or run
	node      string           // selected top-level node: the branch root
	report    procgraph.Report
	placed    []procgraph.Placed
	traceKey  string
	trace     procedural.Trace
	traceStep int
	traceKeys map[string]bool
	// Where paint drew the issue and the node rows, for clicks.
	issueAt image.Rectangle
	rows    map[string]image.Rectangle
	// composed is what placed was composed from. Refresh runs on every
	// edit and click; compose parses the attachment and the baked keys
	// again only after the document or the run changed.
	composed composeKey
}

type composeKey struct {
	doc      *document.Document
	revision uint64
}

var errNoGraph = errors.New("no procedural graph in this scene")

// graphFor loads the graph of the scene's first host, by ID, once per
// scene, or returns nil for a scene without one.
func (e *studio) graphFor(doc *document.Document, name string) *graphPanel {
	if g, ok := e.graphs[name]; ok {
		return g
	}
	if e.graphs == nil {
		e.graphs = map[string]*graphPanel{}
	}
	ids := doc.OpaqueEntities(procgraph.Component)
	if len(ids) == 0 {
		e.graphs[name] = nil
		return nil
	}
	g := &graphPanel{host: ids[0]}
	e.graphs[name] = g
	data, err := doc.Opaque(g.host, procgraph.Component)
	if err != nil {
		g.problem = err.Error()
		return g
	}
	a, err := procgraph.ParseAttachment(data)
	if err != nil {
		g.problem = err.Error()
		return g
	}
	g.source, g.seed = a.Source, a.Seed
	f, err := g.read(e.root)
	if err != nil {
		return g
	}
	if g.gen, g.report, err = procgraph.New(context.Background(), f, g.seed); err != nil {
		g.problem = err.Error()
	}
	return g
}

// read reads and checks the graph file. A graph with an issue is kept for
// the panel and returned with the issue as the error.
func (g *graphPanel) read(root string) (*procgraph.File, error) {
	g.composed = composeKey{} // a new file or run, whatever happens next
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(g.source)))
	if err == nil {
		g.file, err = procgraph.Parse(data)
	}
	if err != nil {
		g.file, g.issue, g.problem = nil, nil, err.Error()
		return nil, err
	}
	g.problem = ""
	g.issue = procgraph.Check(g.file)
	if !slices.ContainsFunc(g.file.Nodes, func(n graphfile.Node) bool { return n.ID == g.node }) {
		g.node = ""
		if len(g.file.Nodes) > 0 {
			g.node = g.file.Nodes[0].ID
		}
	}
	if g.issue != nil {
		return g.file, g.issue
	}
	return g.file, nil
}

// compose rebuilds the preview from the last run, the host's overrides and
// the keys already baked into the scene.
func (g *graphPanel) compose(doc *document.Document) {
	key := composeKey{doc, doc.Revision()}
	if g.composed == key {
		return
	}
	g.composed = key
	g.placed = nil
	if g.gen == nil {
		return
	}
	data, err := doc.Opaque(g.host, procgraph.Component)
	if err != nil {
		g.problem = err.Error()
		return
	}
	a, err := procgraph.ParseAttachment(data)
	if err != nil {
		g.problem = err.Error()
		return
	}
	baked := map[string]bool{}
	for _, id := range doc.OpaqueEntities(procgraph.BakedComponent) {
		raw, _ := doc.Opaque(id, procgraph.BakedComponent)
		var b procgraph.Baked
		if json.Unmarshal(raw, &b) == nil && b.Graph == g.host.String() {
			baked[b.Key] = true
		}
	}
	g.placed = procgraph.Compose(g.gen.Instances(), a, baked)
}

func (g *graphPanel) find(key string) (procgraph.Placed, bool) {
	i := slices.IndexFunc(g.placed, func(p procgraph.Placed) bool { return p.Key == key })
	if i < 0 {
		return procgraph.Placed{}, false
	}
	return g.placed[i], true
}

// edit changes the host's payload as one undo step.
func (g *graphPanel) edit(doc *document.Document, label string, change func(*procgraph.Attachment)) error {
	data, err := doc.Opaque(g.host, procgraph.Component)
	if err != nil {
		return err
	}
	a, err := procgraph.ParseAttachment(data)
	if err != nil {
		return err
	}
	if a.Overrides == nil {
		a.Overrides = map[string]procgraph.Override{}
	}
	change(&a)
	out, err := a.Marshal()
	if err != nil {
		return err
	}
	return doc.SetOpaque(label, g.host, procgraph.Component, out)
}

// handEdit records the position of a preview instance as an override.
func (g *graphPanel) handEdit(doc *document.Document, key string, at vec) error {
	p, ok := g.find(key)
	if !ok {
		return fmt.Errorf("no preview instance %s", key)
	}
	return g.edit(doc, "Move generated "+p.Asset, func(a *procgraph.Attachment) {
		a.Overrides[key] = procgraph.Override{Asset: p.Asset, Position: at, Yaw: p.Yaw}
	})
}

func previewNode(host uuid.UUID, p procgraph.Placed) node {
	pos := vec(p.Position)
	k := generated
	switch {
	case p.Orphan:
		k = orphan
	case p.Overridden:
		k = handEdited
	}
	_, at, _ := strings.Cut(p.Key, "/")
	return node{
		id:    procgraph.PreviewID(host, p.Key),
		name:  fmt.Sprintf("%c %s  %s", " ~*!"[k], p.Asset, at),
		local: pos,
		pose:  world.GlobalTransform{Position: pos, Rotation: procgraph.Rotation(p.Yaw), Scale: vec{1, 1, 1}},
		key:   p.Key,
		kind:  k,
		box:   map2d.Box{MinX: pos[0] - .25, MinY: pos[1] - .25, MaxX: pos[0] + .25, MaxY: pos[1] + .25},
	}
}

// rerun reads the graph file again and regenerates the outputs downstream
// of the selected node. It never edits the scene.
func (e *studio) rerun() error {
	g := e.graph
	if g == nil {
		return errNoGraph
	}
	if e.play != nil {
		return errors.New("stop Play before re-running the graph")
	}
	if g.source == "" {
		return errors.New(g.problem)
	}
	f, err := g.read(e.root)
	if err != nil {
		return err
	}
	var report procgraph.Report
	if g.gen == nil {
		g.gen, report, err = procgraph.New(context.Background(), f, g.seed)
	} else {
		report, err = g.gen.Rerun(context.Background(), f, g.node)
	}
	if err != nil {
		g.problem = err.Error()
		return err
	}
	g.report = report
	g.traceKey, g.trace, g.traceKeys = "", procedural.Trace{}, nil
	what := g.node
	if g.report.Node == "" {
		what = "all outputs"
	}
	e.status = "Re-ran " + what + "    /    " + g.report.String()
	return nil
}

// bake adds the preview to the scene as one undo step and returns the
// entity baked from the selected instance, if it was one.
func (e *studio) bake() (uuid.UUID, error) {
	id := e.current().id
	g := e.graph
	if g == nil {
		return id, errNoGraph
	}
	if e.play != nil {
		return id, errors.New("stop Play before baking")
	}
	doc := e.scene.Document
	g.compose(doc)
	if len(g.placed) == 0 {
		return id, errors.New("nothing to bake: the preview is empty")
	}
	spawns, err := procgraph.Spawns(g.host, g.placed)
	if err != nil {
		return id, err
	}
	ids, err := doc.SpawnAll("Bake "+path.Base(g.source), spawns)
	if len(ids) == 0 {
		return id, err
	}
	if i := slices.IndexFunc(g.placed, func(p procgraph.Placed) bool { return p.Key == e.current().key }); i >= 0 {
		id = ids[i]
	}
	e.status = fmt.Sprintf("Baked %d entities    /    Ctrl+Z removes the whole bake", len(ids))
	return id, err
}

// releaseEdit drops the hand edit of the selected instance: it returns to
// where the graph puts it, or leaves the preview if it is an orphan.
func (e *studio) releaseEdit() error {
	n := e.current()
	switch {
	case e.graph == nil:
		return errNoGraph
	case e.play != nil:
		return errors.New("stop Play before editing the document")
	case n.kind != handEdited && n.kind != orphan:
		return errors.New("select a hand-edited instance")
	}
	e.status = "Released hand edit    /    " + n.key
	return e.graph.edit(e.scene.Document, "Release hand edit", func(a *procgraph.Attachment) { delete(a.Overrides, n.key) })
}

// pickNode selects the next or previous top-level node of the graph.
func (e *studio) pickNode(step int) {
	g := e.graph
	if g == nil || g.file == nil || len(g.file.Nodes) == 0 {
		return
	}
	n := len(g.file.Nodes)
	i := slices.IndexFunc(g.file.Nodes, func(x graphfile.Node) bool { return x.ID == g.node })
	g.node = g.file.Nodes[((i+step)%n+n)%n].ID
	e.status = "Branch    /    " + g.node + "    /    R re-runs it"
}

// selectIssue selects the node that takes the invalid edge, or the first
// call of the subgraph that holds it.
func (e *studio) selectIssue() {
	g := e.graph
	if g == nil || g.issue == nil || g.file == nil {
		return
	}
	owner, _, inside := strings.Cut(g.issue.To, "/")
	for _, n := range g.file.Nodes {
		if !inside && n.ID == owner || inside && n.Op == owner {
			g.node = n.ID
			break
		}
	}
	e.status = "Invalid    /    " + g.issue.Error()
}

// viewRect is the viewport, narrowed by the graph panel when one shows.
func (e *studio) viewRect(size image.Point) image.Rectangle {
	if r := e.wholeView(size); !e.quartersShown() {
		return r
	} else {
		return quarterOf(r)
	}
}

// wholeView is the room between the panels.
func (e *studio) wholeView(size image.Point) image.Rectangle {
	if e.stageOn() {
		_, view, _, _ := e.char.stage.rects(size)
		return view
	}
	if e.fullPlay() {
		return image.Rect(0, topH+1, size.X, size.Y-footH-1)
	}
	if e.settingsBeside() {
		return image.Rect(0, 0, size.X-besideWidth-28, size.Y)
	}
	l, rw := e.dockWidths(size)
	r := image.Rect(l+1, topH+e.tabsHeight()+1, size.X-rw-1, size.Y-footH-1-e.assetsHeight(size))
	if (e.graph != nil || e.layout != nil) && !e.outputHidesGraph(size) || e.char.on {
		r.Max.X -= graphWidth
	}
	r.Max.Y -= e.outputHeight(size)
	return r
}

// tracePlacement walks upstream one operation per click. The cell is replayed
// once on request, never during painting or while playing the scene.
func (e *studio) tracePlacement(key string) {
	g := e.graph
	if g == nil || g.gen == nil || e.play != nil {
		return
	}
	if key != g.traceKey || g.traceStep < 0 {
		trace, err := g.gen.Trace(context.Background(), key, 2048)
		if err != nil {
			e.status = err.Error()
			return
		}
		g.traceKey, g.trace, g.traceStep = key, trace, len(trace.Nodes)-1
		g.traceKeys = make(map[string]bool)
		for _, p := range g.placed {
			if !p.Orphan && p.Cell == *trace.Cell {
				g.traceKeys[p.Key] = true
			}
		}
	}
	for g.traceStep >= 0 {
		n := g.trace.Nodes[g.traceStep]
		g.traceStep--
		if n.Point == nil {
			continue
		}
		root, _, _ := strings.Cut(n.ID, "/")
		g.node = root
		var pins []string
		for _, in := range n.Inputs {
			pins = append(pins, in.Pin+"="+in.Node)
		}
		cell := g.trace.Cell
		e.status = fmt.Sprintf("%s  /  seed %d  /  cell %d,%d  /  %s  %s  /  (%d, %d, %d)", key, g.trace.Seed, cell.X, cell.Z, n.ID, strings.Join(pins, ", "), n.Point.X, n.Point.Y, n.Point.Z)
		for g.traceStep >= 0 && g.trace.Nodes[g.traceStep].Point == nil {
			g.traceStep--
		}
		return
	}
}

// paintGraph lists the graph's nodes over its state, last run and commands.
func (e *studio) paintGraph(p painter, dock image.Rectangle) {
	g := e.graph
	x0, x1 := dock.Min.X+pad, dock.Max.X-pad
	top := p.panel(dock, "Graph", path.Base(g.source))
	g.rows = map[string]image.Rectangle{}
	g.issueAt = image.Rectangle{}

	// From the bottom up: commands, the preview's counts, the last run and
	// the verdict. The nodes take the rest.
	bottom := dock.Max.Y - pad
	if e.play == nil {
		bottom -= ctlH
		p.button(image.Rect(x0, bottom, x1, bottom+ctlH), action{icon: "check", label: "Bake into scene", key: "Ctrl+B"}, press(platform.KeyB, true))
		bottom -= ctlH + 10
		p.button(image.Rect(x0, bottom, x1, bottom+ctlH), action{icon: "refresh", label: "Re-run branch", key: "R"}, press(platform.KeyR, false))
		bottom -= 12
	}
	if e.play == nil && g.gen != nil && len(e.nodes) > 0 {
		if n := e.current(); n.key != "" && n.kind != orphan {
			if placed, ok := g.find(n.key); ok {
				bottom -= ctlH + 6
				label := fmt.Sprintf("Trace cell %d, %d", placed.Cell.X, placed.Cell.Z)
				if g.traceKey == n.key && g.traceStep >= 0 {
					label = "Previous operation"
				}
				p.button(image.Rect(x0, bottom, x1, bottom+ctlH), action{icon: "git-branch", label: label}, button{field: "graph/trace", do: func() { e.tracePlacement(n.key) }})
			}
		}
	}
	var edited, orphans int
	for _, pl := range g.placed {
		if pl.Overridden {
			edited++
		}
		if pl.Orphan {
			orphans++
		}
	}
	bottom -= 36 + 3*20
	y := p.section(dock, bottom, "Preview", "")
	if e.play != nil {
		p.text(image.Rect(x0, y, x1, y+20), "Hidden during Play", theme.Small, theme.Quiet, false)
	} else {
		count := func(n int, c uint32) uint32 {
			if n == 0 {
				return theme.Quiet
			}
			return c
		}
		y = p.pair(x0, x1, y, "Instances", fmt.Sprint(len(g.placed)), theme.Bright)
		y = p.pair(x0, x1, y, "Moved by hand", fmt.Sprint(edited), count(edited, theme.Warn))
		p.pair(x0, x1, y, "Orphans", fmt.Sprint(orphans), count(orphans, theme.Danger))
	}
	if g.report.Changes != nil {
		changes := g.report.Changes[:min(2, len(g.report.Changes))]
		what := "whole graph"
		if g.report.Node != "" {
			what = "from " + g.report.Node
		}
		bottom -= 44 + 20*len(changes)
		y = p.section(dock, bottom, "Last run", what)
		for _, c := range changes {
			x := p.text(image.Rect(x0, y, x1, y+20), c.Output, theme.Small, theme.Soft, false)
			p.put(image.Rect(x+8, y, x0+136, y+20), fmt.Sprintf("%d/%d cells", len(c.Cells), c.Total), theme.Small, theme.Quiet, false, alignRight)
			edge := x1
			for _, d := range []struct {
				n    int
				sign string
				c    uint32
			}{{c.Moved, "~", theme.Warn}, {c.Removed, "−", theme.Danger}, {c.Added, "+", theme.Good}} {
				if d.n > 0 {
					s := fmt.Sprintf("%s%d", d.sign, d.n)
					p.put(image.Rect(x0+140, y, edge, y+20), s, theme.Small, d.c, false, alignRight)
					edge -= p.width(s, theme.Small, false) + 8
				}
			}
			y += 20
		}
	}
	switch {
	case g.issue != nil:
		bottom -= 104
		y = p.heading(dock, bottom, "First invalid edge", "")
		line1, line2 := g.issue.To, g.issue.Reason
		if g.issue.Edge() {
			line1 = fmt.Sprintf("%s → %s.%s", g.issue.From, g.issue.To, g.issue.Pin)
			if g.issue.Got == 0 || g.issue.Got == g.issue.Want {
				line2 = fmt.Sprintf("%s, pin wants %s", g.issue.Reason, g.issue.Want)
			}
		}
		g.issueAt = image.Rect(x0, y, x1, y+64)
		bg := uint32(theme.Coal)
		if p.over(g.issueAt) {
			bg = theme.Steel
		}
		p.box(g.issueAt, 5, bg, theme.Danger)
		p.icon("warning", x0+16, y+16, 14, theme.Danger)
		p.text(image.Rect(x0+30, y+6, x1-8, y+26), line1, theme.Body, theme.Bright, true)
		p.paragraph(x0+30, x1-8, y+26, line2, theme.Soft, 2)
		e.buttons = append(e.buttons, button{field: "graph/issue", name: line1, value: line2, bounds: g.issueAt, do: e.selectIssue})
	case g.problem != "":
		bottom -= 82
		y = p.verdict(x0, x1, bottom+4, "warning", "Graph not run", theme.Danger)
		p.paragraph(x0+22, x1, y, g.problem, theme.Soft, 3)
	default:
		bottom -= 34
		p.verdict(x0, x1, bottom+4, "check", "Graph valid", theme.Jade)
	}
	if g.file == nil {
		return
	}

	p.text(image.Rect(x0, top+6, x1-60, top+28), fmt.Sprintf("Seed %d,  cell %d m", g.seed, g.file.Cell), theme.Small, theme.Quiet, false)
	x := x1
	for _, k := range []struct {
		name string
		key  platform.Key
	}{{"]", platform.KeyRightBracket}, {"[", platform.KeyLeftBracket}} {
		left := p.keycap(x, top+17, k.name, theme.Soft, theme.Bevel)
		name := "Next graph node"
		if k.key == platform.KeyLeftBracket {
			name = "Previous graph node"
		}
		p.register(image.Rect(left, top+8, x, top+26), button{name: name, key: k.key, shortcut: k.name})
		x = left - 4
	}
	top += 34
	nrows := max(1, (bottom-top)/rowH)
	sel := max(0, slices.IndexFunc(g.file.Nodes, func(n graphfile.Node) bool { return n.ID == g.node }))
	start := sel / nrows * nrows
	for i := start; i < min(len(g.file.Nodes), start+nrows); i++ {
		n := g.file.Nodes[i]
		y := top + rowH*(i-start)
		what := n.Op
		if what == "" {
			what = fmt.Sprint(procgraphType(n))
		}
		it := entryRow{icon: "git-branch", label: n.ID, note: strings.Replace(what, ":", " ", 1), selected: n.ID == g.node}
		if g.issue != nil && (g.issue.From == n.ID || g.issue.To == n.ID) {
			it.icon, it.tint = "warning", theme.Danger
		}
		r := image.Rect(dock.Min.X+rowInset, y, dock.Max.X-rowInset, y+rowH-2)
		g.rows[n.ID] = r
		p.row(r, it, button{field: "graph/node/" + n.ID, do: func() {
			g.node = n.ID
			e.status = "Branch    /    " + n.ID + "    /    R re-runs it"
		}})
	}
	p.scroll(dock.Max.X, top, bottom, start, nrows, len(g.file.Nodes))
}

func procgraphType(n graphfile.Node) string {
	switch {
	case n.Scalar != nil:
		return fmt.Sprintf("scalar %d", *n.Scalar)
	case n.Bounds != nil:
		return "bounds"
	}
	return "constant"
}
