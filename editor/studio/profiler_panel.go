package studio

import (
	"cmp"
	"fmt"
	"image"
	"path"
	"slices"
	"strconv"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/core/contracts/perf"
	"github.com/trogonengine/trogon/diagnostics/sceneprofile"
	theme "github.com/trogonengine/ui/style/studio"
)

type usageColumnSpec struct{ key, label string }

var usageColumns = []usageColumnSpec{
	{"name", "Object"}, {"ram", "RAM estimate"}, {"gpu", "GPU estimate"}, {"triangles", "Triangles"}, {"logic", "Logic / tick"}, {"components", "Components"},
}

type profilerPanel struct {
	columns      []usageColumnSpec
	sample       *usageSample
	sheet        *sheet
	column       int
	ascending    bool
	byID         map[string]*sceneprofile.Object
	ordered      []*sceneprofile.Object
	assetFilter  sceneprofile.Resource
	growingAsset sceneprofile.Resource
	// Keep filtering and sorting off the paint path while Play is moving.
	cached []sheetRow
	query  string
}

func (e *studio) openProfiler() {
	if !e.canSheet() || e.scene == nil || e.scene.Document == nil {
		return
	}
	v := &profilerPanel{column: 1, columns: usageColumns}
	s := &sheet{name: "profiler", title: "Performance profiler", ask: "Search objects, components or assets", width: 898, minRows: 10, rowHeight: 39, chart: 118}
	v.sheet = s
	s.paintChart = v.paintHeader
	s.paintDetail = v.paintObject
	s.rows = func(q string) []sheetRow { return v.rows(e, q) }
	s.leavePreview = func() { v.sample.finish(e, time.Now()) }
	s.animate = func(now time.Time) bool {
		if v.sample.start.IsZero() || now.Sub(v.sample.start) < time.Second {
			return false
		}
		v.complete(e, now)
		return true
	}
	s.foot = []popupItem{
		{action{icon: "refresh", label: "New sample", primary: true}, func() { v.capture(e) }},
		{action{icon: "copy", label: "Copy JSON", off: e.win == nil}, func() {
			v.complete(e, time.Now())
			if err := v.sample.report.copy(e); err != nil {
				s.problem = sentence(err)
				return
			}
			s.problem = ""
			e.status = "Performance report copied"
			s.foot[1].icon = "check"
		}},
		{action{icon: "meter", label: "Overview"}, func() { v.complete(e, time.Now()); v.overview(e) }},
		{action{icon: "assets", label: "Resources"}, func() { v.complete(e, time.Now()); v.resources(e) }},
	}
	if _, ok := e.performance.(perf.SystemSource); ok {
		s.foot = append(s.foot, popupItem{action{label: "Systems"}, func() { v.complete(e, time.Now()); v.systems(e) }})
	}
	if len(e.open) > 1 {
		s.foot = append(s.foot, popupItem{action{icon: "scene-file", label: "Compare scenes"}, func() { v.complete(e, time.Now()); v.scenes(e) }})
	}
	e.showSheet(s)
	v.capture(e)
}

func (v *profilerPanel) capture(e *studio) {
	prior := v.sample
	if prior != nil {
		prior.finish(e, time.Now())
	}
	v.sample = newUsageSample(e)
	if prior != nil && prior.report.Scene == v.sample.report.Scene && prior.report.InPlay == v.sample.report.InPlay {
		delta := int64(v.sample.report.SceneRAM) - int64(prior.report.SceneRAM)
		v.sample.report.RAMChange = &delta
		changes := v.sample.report.Compare(prior.report.Baseline())
		v.sample.report.Changes = &changes
		if len(v.columns) == len(usageColumns) {
			v.columns = slices.Insert(slices.Clone(usageColumns), 2, usageColumnSpec{"growth", "Δ RAM"})
			if v.column >= 2 {
				v.column++
			}
		}
	} else {
		v.columns = usageColumns
		v.column, v.ascending = 1, false
		v.assetFilter = sceneprofile.Resource{}
	}
	v.growingAsset = sceneprofile.Resource{}
	for _, a := range v.sample.report.Assets {
		if a.RAMChange > v.growingAsset.RAMChange {
			v.growingAsset = a
		}
	}
	if id := v.assetFilter.Asset; id != "" {
		v.assetFilter = sceneprofile.Resource{}
		for _, a := range v.sample.report.Assets {
			if a.Asset == id {
				v.assetFilter = a
				break
			}
		}
	}
	v.byID = make(map[string]*sceneprofile.Object, len(v.sample.report.Objects))
	v.ordered = nil
	for i := range v.sample.report.Objects {
		o := &v.sample.report.Objects[i]
		v.byID[o.ID.String()] = o
		v.ordered = append(v.ordered, o)
	}
	if len(v.sheet.foot) > 4 && v.sheet.foot[4].label == "Systems" {
		v.sheet.foot[4].off = len(v.sample.report.Systems) == 0
	}
	v.sheet.foot[1].icon = "copy"
	v.sheet.foot[3].off = len(v.sample.report.Assets) == 0
	v.sort()
	e.editSheet(v.sheet.text)
}

func (v *profilerPanel) complete(e *studio, now time.Time) {
	if v.sample.start.IsZero() {
		return
	}
	v.sample.finish(e, now)
	v.cached = nil
	if v.columns[v.column].key == "logic" {
		v.sort()
		v.sheet.placed = false
		v.sheet.top = 0
	}
	v.sheet.stale = true
}

func (v *profilerPanel) sort() {
	v.cached = nil
	key := v.columns[v.column].key
	slices.SortFunc(v.ordered, func(a, b *sceneprofile.Object) int { return sceneprofile.Compare(a, b, key, v.ascending) })
}

func (v *profilerPanel) rows(e *studio, q string) []sheetRow {
	if v.cached != nil && v.query == q {
		return v.cached
	}
	v.cached, v.query = make([]sheetRow, 0, len(v.ordered)), q
	for _, o := range v.ordered {
		if id := v.assetFilter.Asset; id != "" && !slices.ContainsFunc(o.Resources, func(a sceneprofile.Resource) bool { return a.Asset == id }) {
			continue
		}
		if q != "" && !matches(q, o.SearchText()) {
			continue
		}
		v.cached = append(v.cached, sheetRow{id: o.ID.String(), label: o.Name, raw: true, note: "RAM " + fileSize(int64(o.RAM)) + " · GPU " + fileSize(int64(o.GPU)), do: func() {
			v.complete(e, time.Now())
			v.detail(e, o)
		}})
	}
	return v.cached
}

func (v *profilerPanel) metrics() [5][2]string {
	r := &v.sample.report
	values := [5][2]string{{"Object RAM estimate", fileSize(int64(r.SceneRAM))}, {"Studio RSS", "—"}, {"Go heap", fileSize(int64(r.HeapBytes))}, {"Studio CPU", "—"}, {"Device VRAM", "—"}}
	if r.RSSBytes != 0 {
		values[1][1] = fileSize(int64(r.RSSBytes))
	}
	if !v.sample.start.IsZero() {
		values[3][1] = "…"
	} else if r.ProcessCPUPercent != nil {
		values[3][1] = fmt.Sprintf("%.1f%%", *r.ProcessCPUPercent)
	}
	if r.Renderer != nil {
		values[4][1] = fileSize(int64(r.Renderer.VRAMBytes))
	}
	return values
}

func (v *profilerPanel) paintHeader(p painter, r image.Rectangle) {
	x, y, end := r.Min.X, r.Min.Y, r.Max.X
	p.box(image.Rect(x, y, end, y+56), 6, theme.Coal, theme.Seam)
	for i, item := range v.metrics() {
		at := x + i*r.Dx()/5
		next := x + (i+1)*r.Dx()/5
		if i != 0 {
			p.vline(at, y+10, y+46, theme.Seam)
		}
		p.text(image.Rect(at+12, y+4, next-4, y+25), item[0], theme.Small, theme.Quiet, false)
		ink := uint32(theme.Bright)
		if i == 0 {
			ink = theme.Jade
		}
		p.own().text(image.Rect(at+12, y+24, next-4, y+51), item[1], theme.Title, ink, true)
	}
	y += 60
	report := &v.sample.report
	info := "Select an object for its memory breakdown."
	if !v.sample.start.IsZero() {
		info = "Sampling for one second…"
	} else if report.MissingAssets > 0 {
		info = "Unloaded assets excluded. See Overview."
	}
	var at int
	if a := v.assetFilter; a.Asset != "" {
		label := profileLabel(p.e, a)
		if a.Missing {
			label += " · " + a.Asset
		}
		at = min(x+p.own().width(label, theme.Small, true)+36, end-240)
		chip := image.Rect(x, y+1, at, y+23)
		p.box(chip, 4, theme.Selected, theme.Selected)
		p.own().text(image.Rect(x+8, y, at-22, y+24), label, theme.Small, theme.Jade, true)
		p.icon("close", at-12, y+12, 12, theme.Jade)
		p.register(chip, button{name: "Clear resource filter", tip: "Clear resource filter", value: label, field: "sheet/profiler/clear-resource", do: func() {
			v.assetFilter, v.cached = sceneprofile.Resource{}, nil
			p.e.editSheet(v.sheet.text)
		}})
	} else {
		if report.Changes != nil {
			info = "Δ RAM " + profileDelta(*report.RAMChange)
			if a := v.growingAsset; a.RAMChange > 0 {
				info += "   ·   " + profileLabel(p.e, a) + " " + profileDelta(a.RAMChange)
			} else {
				info += "   ·   " + p.e.say("Resources") + " " + profileDelta(report.Changes.AssetChange)
			}
			if report.MissingAssets > 0 {
				info += "   ·   " + p.e.say("Unloaded assets") + " " + strconv.Itoa(report.MissingAssets)
			}
			at = p.own().text(image.Rect(x+3, y, end-190, y+24), info, theme.Small, theme.Soft, false)
		} else {
			at = p.text(image.Rect(x+3, y, end-190, y+24), info, theme.Small, theme.Soft, false)
		}
	}
	count := fmt.Sprintf("%s   ·   %d / %d", path.Base(report.Scene), len(v.cached), len(v.ordered))
	p.own().put(image.Rect(at+8, y, end-4, y+24), count+"   ·   "+report.Captured.Format("15:04:05"), theme.Small, theme.Quiet, false, alignRight)
	y += 27
	paintUsageColumns(p, image.Rect(x, y, end, r.Max.Y), v.columns, v.column, v.ascending, func(i int, ascending bool) {
		v.column, v.ascending = i, ascending
		v.sort()
		p.e.editSheet(v.sheet.text)
	})
}

func paintUsageColumns(p painter, r image.Rectangle, columns []usageColumnSpec, column int, ascending bool, sort func(int, bool)) {
	for i, col := range columns {
		label := col.label
		box := usageColumn(r, i, len(columns))
		ink := uint32(theme.Soft)
		active := i == column
		if active {
			ink = theme.Jade
			p.box(box, 4, theme.Selected, theme.Selected)
		} else if p.over(box) {
			p.box(box, 4, theme.Raised, theme.Raised)
		}
		text := p.e.say(label)
		if active {
			if ascending {
				text += " ↑"
			} else {
				text += " ↓"
			}
		}
		align := alignRight
		if i == 0 {
			align = alignLeft
		}
		p.own().put(box.Inset(5), text, theme.Small, ink, true, align)
		p.register(box, button{name: label, selected: active, field: "sheet/" + p.e.sheet.name + "/sort/" + strconv.Itoa(i), do: func() {
			if active {
				sort(i, !ascending)
			} else {
				sort(i, i == 0)
			}
		}})
	}
}

func usageColumn(r image.Rectangle, i, count int) image.Rectangle {
	// Leave more space for object names. The numeric columns share the rest.
	w := min(118, r.Dx()*14/100)
	if count == 7 {
		w = min(106, r.Dx()/8)
	}
	left := r.Min.X
	if i != 0 {
		left = r.Max.X - (count-i)*w
	}
	return image.Rect(left, r.Min.Y, r.Max.X-(count-i-1)*w-2, r.Max.Y)
}

func usageTime(ns int64) string {
	if ns >= 1000000 {
		return fmt.Sprintf("%.2f ms", float64(ns)/1e6)
	}
	if ns < 1000 {
		return fmt.Sprintf("%d ns", ns)
	}
	return fmt.Sprintf("%.1f µs", float64(ns)/1e3)
}

func (v *profilerPanel) paintObject(p painter, r image.Rectangle, it sheetRow, fg uint32) {
	o := v.byID[it.id]
	if o == nil {
		return
	}
	mid := (r.Min.Y + r.Max.Y) / 2
	for i, col := range v.columns {
		var value string
		switch col.key {
		case "name":
			value = o.Name
		case "ram":
			value = fileSize(int64(o.RAM))
		case "growth":
			value = profileDelta(o.RAMChange)
		case "gpu":
			value = fileSize(int64(o.GPU))
		case "triangles":
			value = strconv.Itoa(o.Triangles)
		case "logic":
			value = "—"
			if ticks := v.sample.report.Ticks; ticks > 0 && o.LogicCalls+o.ScriptCalls > 0 && v.sample.start.IsZero() {
				value = usageTime((o.LogicNS + o.ScriptNS) / int64(ticks))
			}
		case "components":
			value = strconv.Itoa(o.ComponentCount)
		}
		box := usageColumn(r, i, len(v.columns))
		ink := fg
		if i == 0 {
			p.icon("cube", box.Min.X+10, mid, 15, theme.Quiet)
			p.own().text(image.Rect(box.Min.X+26, r.Min.Y, box.Max.X-5, r.Max.Y), value, theme.Body, ink, false)
			continue
		}
		if v.column == i {
			ink = theme.Jade
		}
		p.own().put(box.Inset(5), value, theme.Body, ink, i == v.column, alignRight)
		if i == 1 && v.sample.report.SceneRAM > 0 && o.RAM > 0 {
			x := box.Min.X + 6
			end := box.Max.X - 6
			y := r.Max.Y - 4
			p.fill(image.Rect(x, y, end, y+2), theme.Bevel)
			p.fill(image.Rect(x, y, x+max(1, int(float64(end-x)*float64(o.RAM)/float64(v.sample.report.SceneRAM))), y+2), theme.Jade)
		}
	}
}

func (v *profilerPanel) showReport(e *studio, title, note string, rows []sheetRow, object *sceneprofile.Object) {
	back := func() { e.showSheet(v.sheet) }
	s := &sheet{name: "profiler-report", title: title, note: note, width: 800, readOnly: true, back: back, dismiss: back, rows: func(string) []sheetRow { return rows }}
	s.foot = []popupItem{{action{label: "Back", key: "Esc"}, back}}
	if object == nil {
		e.addCaptureAction(s)
	}
	if object != nil {
		s.foot = append(s.foot, popupItem{action{label: "Show in scene", icon: "selection", primary: true, off: e.at(object.ID) < 0}, func() {
			if e.at(object.ID) < 0 {
				s.problem = "Object is no longer in this scene."
				return
			}
			e.closeSheet()
			e.selectIDs([]uuid.UUID{object.ID})
		}})
	}
	e.showSheet(s)
}

func profileDelta(n int64) string {
	if n > 0 {
		return "+" + fileSize(n)
	}
	if n < 0 {
		return "−" + fileSize(-n)
	}
	return "0 B"
}

func (v *profilerPanel) detail(e *studio, o *sceneprofile.Object) {
	rows := []sheetRow{{label: o.Name, raw: true, note: o.ID.String()}, {label: "RAM estimate", note: fileSize(int64(o.RAM))}, {label: "GPU upload estimate", note: fileSize(int64(o.GPU))}, {label: "Triangles", note: strconv.Itoa(o.Triangles)}}
	if v.sample.report.RAMChange != nil && o.RAMChange != 0 {
		rows = append(rows, sheetRow{label: "RAM change since last sample", note: profileDelta(o.RAMChange)})
	}
	if o.Added {
		rows = append(rows, sheetRow{label: "New since last sample", icon: "add"})
	}
	if o.Redistributed != 0 {
		rows = append(rows, sheetRow{label: "RAM shifted between objects", note: profileDelta(o.Redistributed)})
		rows = append(rows, textRows(e.say("This part of the change comes from assets whose total size stayed the same."))...)
	}
	if total := v.sample.report.SceneRAM; total > 0 {
		rows[1].note += fmt.Sprintf("   ·   %.1f%%", float64(o.RAM)*100/float64(total))
	}
	if o.SharedRAM != 0 {
		rows = append(rows, sheetRow{label: "Exclusive RAM", note: fileSize(int64(o.RAM - o.SharedRAM))},
			sheetRow{label: "Shared RAM (this object)", note: fileSize(int64(o.SharedRAM))})
	}
	for _, t := range []struct {
		name     string
		calls    int
		ns, peak int64
	}{{"Graph per update", o.LogicCalls, o.LogicNS, o.LogicPeakNS}, {"Script per update", o.ScriptCalls, o.ScriptNS, o.ScriptPeakNS}} {
		if t.calls > 0 {
			rows = append(rows, sheetRow{label: t.name, note: usageTime(t.ns/int64(t.calls)) + " × " + strconv.Itoa(t.calls) + "   ·   " + e.say("Peak") + " " + usageTime(t.peak)})
		}
	}
	for _, g := range []struct {
		label string
		items []sceneprofile.Resource
	}{{"Resources", o.Resources}, {"Components", o.Components}} {
		if len(g.items) == 0 {
			continue
		}
		rows = append(rows, sheetRow{heading: true, label: g.label})
		list := slices.Clone(g.items)
		slices.SortStableFunc(list, func(a, b sceneprofile.Resource) int { return cmp.Compare(b.RAM, a.RAM) })
		for _, part := range list {
			label := profileLabel(e, part)
			if part.Missing {
				label += " · " + part.Asset
			}
			note := fileSize(int64(part.RAM))
			if part.GPU > 0 {
				note += "   ·   GPU " + fileSize(int64(part.GPU))
			}
			if part.Owners > 1 {
				note = e.say("Shared") + " × " + strconv.Itoa(part.Owners) + "   ·   " + note
			}
			if part.Missing {
				note = "—"
			}
			rows = append(rows, sheetRow{label: label, raw: true, note: note})
		}
	}
	v.showReport(e, "Object usage", "Shared resources are divided among the objects that reference them.", rows, o)
}

func (v *profilerPanel) overview(e *studio) {
	r := &v.sample.report
	rows := []sheetRow{}
	section := func(name string) { rows = append(rows, sheetRow{heading: true, label: name}) }
	line := func(name, note string) { rows = append(rows, sheetRow{label: name, note: note}) }
	size := func(name string, n uint64) { line(name, fileSize(int64(n))) }
	rows = append(rows, e.diagnosisRows(r.Diagnosis)...)
	section("Scene objects")
	line("Scene", r.Scene)
	var biggest, slowest *sceneprofile.Object
	for i := range r.Objects {
		o := &r.Objects[i]
		if biggest == nil || o.RAM > biggest.RAM {
			biggest = o
		}
		if slowest == nil || o.ScriptNS+o.LogicNS > slowest.ScriptNS+slowest.LogicNS {
			slowest = o
		}
	}
	if biggest != nil && r.SceneRAM > 0 {
		line("Highest RAM", biggest.Name+fmt.Sprintf("   ·   %.1f%%", float64(biggest.RAM)*100/float64(r.SceneRAM)))
	}
	if slowest != nil && r.Ticks > 0 && slowest.ScriptCalls+slowest.LogicCalls > 0 {
		line("Most logic time", slowest.Name+"   ·   "+usageTime((slowest.ScriptNS+slowest.LogicNS)/int64(r.Ticks)))
	}
	line("Objects", strconv.Itoa(len(r.Objects)))
	size("RAM estimate", r.SceneRAM)
	if r.RAMChange != nil {
		line("RAM change since last sample", profileDelta(*r.RAMChange))
	}
	if c := r.Changes; c != nil {
		line("New objects", fmt.Sprintf("%d   ·   %s", c.Added, profileDelta(int64(c.AddedRAM))))
		line("Removed objects", fmt.Sprintf("%d   ·   %s", c.Removed, profileDelta(-int64(c.RemovedRAM))))
		line("Resource RAM change", profileDelta(c.AssetChange))
		if a := v.growingAsset; a.RAMChange > 0 {
			line("Largest resource increase", profileLabel(e, a)+"   ·   "+profileDelta(a.RAMChange))
		}
		if c.PreviousMissing != r.MissingAssets {
			line("Unloaded assets", fmt.Sprintf("%d → %d", c.PreviousMissing, r.MissingAssets))
		}
	}
	size("GPU upload estimate", r.UploadBytes)
	line("Triangles", strconv.Itoa(r.Triangles))
	if r.Changes == nil || r.Changes.PreviousMissing == r.MissingAssets {
		line("Unloaded assets", strconv.Itoa(r.MissingAssets))
	}
	line("Play ticks sampled", strconv.FormatUint(r.Ticks, 10))
	section("Studio process")
	metrics := v.metrics()
	for _, m := range metrics[1:4] {
		line(m[0], m[1])
	}
	line("Heap objects", strconv.FormatUint(r.HeapObjects, 10))
	line("GC cycles", strconv.FormatUint(r.GCCycles, 10))
	line("Sample duration", fmt.Sprintf("%.2f s", r.SampleSeconds))
	section("Renderer")
	if g := r.Renderer; g != nil {
		size("Device VRAM", g.VRAMBytes)
		if g.BudgetBytes > 0 {
			size("VRAM budget", g.BudgetBytes)
		}
		if g.HeapBudgetBytes > 0 {
			size("Device heap", g.HeapBytes)
			size("Device heap budget", g.HeapBudgetBytes)
		}
		size("Meshes", g.MeshBytes)
		size("Textures", g.TextureBytes)
		size("Render targets", g.TargetBytes)
		size("Shadows", g.ShadowBytes)
		line("Dropped mip levels", strconv.FormatUint(g.DroppedMips, 10))
		line("Over-budget uploads", strconv.FormatUint(g.OverBudget, 10))
		if g.Frames > 0 && r.SampleSeconds > 0 {
			line("Viewport frames", fmt.Sprintf("%d  ·  %.1f fps", g.Frames, float64(g.Frames)/r.SampleSeconds))
			line("Draw calls per frame", fmt.Sprintf("%.1f", float64(g.Draws)/float64(g.Frames)))
			line("Instances per frame", fmt.Sprintf("%.1f", float64(g.Instances)/float64(g.Frames)))
		}
	} else {
		line("Renderer unavailable", "—")
	}
	v.showReport(e, "Performance overview", "CPU uses one core as 100%. Object estimates exclude engine overhead.", rows, nil)
}
