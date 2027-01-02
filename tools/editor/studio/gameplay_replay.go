package studio

import (
	"fmt"
	"image"
	"math/bits"
	"strings"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
	"github.com/trogonengine/trogon/foundation/core/gameplay/code"
	"github.com/trogonengine/trogon/foundation/core/gameplay/scenario"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// Keep a single disposable world. Forward seeks resume it, backward seeks
// rebuild it from the Go preview. Memory is independent of the tick count.
type checkReplay struct {
	st     world.Store
	run    *scenario.Run
	target int
	id     uuid.UUID
	paths  map[uuid.UUID]gameplay.Trace
}

func (e *studio) seekReplay(c *graphChecks, tick int) {
	e.seekReplayGraph(c, tick, e.logic.id)
}

func (e *studio) seekReplayGraph(c *graphChecks, tick int, id uuid.UUID) {
	if e.program == nil || e.logic.checks != c || !e.logicOpen() || e.play != nil || c.run != nil || tick < 1 || tick > c.report.Ticks {
		return
	}
	r := c.replay
	if r == nil || tick < r.run.Report.Ticks {
		st, err := e.checkStore()
		if err != nil {
			e.fail(err)
			return
		}
		run, err := scenario.StartReplay(st, c.cases[c.caseIndex].spec.Inputs, c.report.Ticks)
		if err != nil {
			e.fail(err)
			return
		}
		r = &checkReplay{st: st, run: run}
		c.replay = r
	}
	r.target, r.id = tick, id
	e.pollGameplayChecks()
	e.redraw()
}

func (e *studio) pollCheckReplay(c *graphChecks) {
	r := c.replay
	if r.run.Report.Ticks == r.target {
		return
	}
	until := time.Now().Add(5 * time.Millisecond)
	for r.run.Report.Ticks < r.target {
		var err error
		if r.run.Report.Ticks+1 == r.target {
			r.paths, err = r.run.StepTraced(r.st)
		} else {
			err = r.run.Step(r.st)
		}
		if err != nil {
			e.showGameplayCheck(c, c.at)
			e.fail(err)
			return
		}
		if r.run.Report.Ticks < r.target && time.Now().After(until) {
			e.redraw()
			return
		}
	}
	for i, n := range e.nodes {
		if n.id == r.id && e.selectReplayGraph(r, i) {
			e.redraw()
			return
		}
	}
	e.showGameplayCheck(c, c.at)
	e.redraw()
}

func (e *studio) selectReplayGraph(r *checkReplay, index int) bool {
	n := e.nodes[index]
	path, ok := r.paths[n.id]
	if !ok || n.key != "" || r.run.Report.Ticks != r.target {
		return false
	}
	e.pick(index, false)
	e.logic.id, r.id = n.id, n.id
	e.logic.loadRules(path.Program)
	// Programs have only forward edges, so the highest visited bit is the
	// last executed instruction, even when an entire branch was skipped.
	e.logic.selected = max(0, bits.Len32(path.Visited)-1)
	return true
}

// The upper lane groups nearby checks for easy selection. This continuous
// ruler maps the full range linearly, including ticks with no assertions.
func (e *studio) paintReplayTrack(p painter, r image.Rectangle, c *graphChecks, tick int) {
	p.fill(r, theme.Rail)
	p.hline(r.Min.X, r.Max.X, r.Min.Y, theme.Seam)
	x, z, y := r.Min.X+pad, r.Max.X-pad, r.Min.Y+20
	end := c.report.Ticks
	step := func(left, delta int, key, label, name string) {
		n := tick + delta
		p.button(image.Rect(left, y-14, left+28, y+14), action{label: label, off: n < 1 || n > end},
			button{field: "gameplay/replay-" + key, name: name, do: func() { e.seekReplay(c, n) }})
	}
	step(x, -1, "prev", "‹", "Previous tick")
	step(x+34, 1, "next", "›", "Next tick")
	x += 76
	left := x + 112
	track := image.Rect(left-5, y-14, z+6, y+14)
	at := func(px int) int {
		w := max(1, z-left)
		return 1 + (min(w, max(0, px-left))*(end-1)+w/2)/w
	}
	cursor := left + ((tick-1)*(z-left)+(end-1)/2)/(end-1)
	p.box(image.Rect(left, y-2, z, y+2), 2, theme.Steel, theme.Steel)
	if cursor > left {
		p.box(image.Rect(left, y-2, cursor, y+2), 2, theme.Jade, theme.Jade)
	}
	p.box(image.Rect(cursor-5, y-5, cursor+5, y+5), 5, theme.Jade, theme.Jade)
	label, tint := fmt.Sprintf("Tick %d / %d", tick, end), uint32(theme.Bright)
	if p.over(track) {
		px := min(z, max(left, e.mouse.X))
		p.fill(image.Rect(px-1, y-7, px+1, y+7), theme.Orange)
		label, tint = fmt.Sprintf("Go to %d", at(px)), theme.Orange
	}
	p.text(image.Rect(x, y-11, left-5, y+11), label, theme.Small, tint, true)
	p.register(track, button{field: "gameplay/replay-seek", name: "Inspect tick", value: fmt.Sprint(tick),
		begin: func(pt image.Point) { e.seekReplay(c, at(pt.X)) },
		do:    func() { e.seekReplay(c, tick) }})
}

func (e *studio) paintReplayState(p painter, dock image.Rectangle, r *checkReplay, y, bottom int) {
	x, z := dock.Min.X+pad, dock.Max.X-pad
	obj, _ := r.st.Lookup(e.logic.id)
	t := r.paths[e.logic.id]
	g := r.st.Get(obj, gameplay.GraphComponentID).(*gameplay.Graph)
	y = p.section(dock, y, e.current().name, fmt.Sprintf("Tick %d", r.target))
	if tr, ok := r.st.Get(obj, world.TransformComponentID).(*world.Transform); ok {
		v := tr.Position
		y = p.pair(x, z, y, "Position", fmt.Sprintf("%.5g, %.5g, %.5g", v[0], v[1], v[2]), theme.Bright)
	}
	if l, ok := r.st.Get(obj, gfx.SceneLightComponentID).(*gfx.SceneLight); ok {
		y = p.pair(x, z, y, "Intensity", fmt.Sprint(l.Intensity), theme.Bright)
	}
	y = p.pair(x, z, y, "Flag", fmt.Sprint(g.Flag), theme.Bright)
	signals := func(name string, mask uint32) {
		if mask == 0 {
			y = p.pair(x, z, y, name, "—", theme.Quiet)
			return
		}
		var list []string
		for ; mask != 0; mask &= mask - 1 {
			list = append(list, fmt.Sprint(bits.TrailingZeros32(mask)+1))
		}
		y = p.pair(x, z, y, name, strings.Join(list, ", "), theme.Jade)
	}
	signals("Sent", t.Sent)
	signals("Pending", g.Pending)
	signals("Received", t.Received)
	i := e.logic.selected
	n := e.logic.nodes[i]
	state := "Executed"
	if t.Visited&(1<<i) == 0 {
		state = "Skipped"
	} else if n.Branch() {
		state = fmt.Sprint(t.Passed&(1<<i) != 0)
	}
	y = p.section(dock, y+10, e.goLocation(i), state)
	y = p.paragraph(x, z, y, code.Call(n), theme.Soft, max(1, (bottom-y-5)/17))
	if y+52 < bottom {
		p.paragraph(x, z, y+14, "Select another graph in the hierarchy to inspect it at this tick.", theme.Quiet, 3)
	}
}
