package studio

import (
	"cmp"
	"fmt"
	"image"
	"slices"
	"strconv"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/perf"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

func durationText(d time.Duration) string { return usageTime(int64(d)) }
func percentileText(d perf.Distribution) string {
	return durationText(d.P50) + " / " + durationText(d.P95) + " / " + durationText(d.P99)
}

// The chart and the table both refer to the snapshot before the panel
// opened. Filtering or selecting a frame cannot advance the window.
func (v *profilerPanel) systems(e *studio) {
	e.showSystemTimings(&v.sample.report, v.sheet, false)
}

func (e *studio) showSystemTimings(report *usageReport, parent *sheet, recorded bool) {
	if len(report.Frames) == 0 || report.Diagnosis == nil {
		return
	}
	back := func() { e.showSheet(parent) }
	s := &sheet{name: "profiler-systems", title: "Engine systems", note: "Select a frame or a system. Parallel durations can overlap.", width: 904, chart: 117, minRows: 7, rowHeight: 44,
		ask: "Search systems, plugins or stages", back: back, dismiss: back, foot: []popupItem{{action{label: "Back", key: "Esc"}, back}}}
	if !recorded {
		e.addCaptureAction(s)
	} else {
		s.note = report.Diagnosis.Scene
	}
	detail := func(title, note string, rows []sheetRow) {
		close := func() { e.showSheet(s) }
		e.showSheet(&sheet{name: "profiler-timing", title: title, note: note, width: 790, readOnly: true, back: close, dismiss: close,
			rows: func(string) []sheetRow { return rows }, foot: []popupItem{{action{label: "Back", key: "Esc"}, close}}})
	}
	columns := []usageColumnSpec{{"name", "System"}, {"calls", "Calls"}, {"p50", "P50"}, {"p95", "P95"}, {"p99", "P99"}, {"peak", "Peak"}, {"total", "Total time"}}
	items := slices.Clone(report.Systems)
	active, ascending := len(columns)-1, false
	var cached []sheetRow
	var query string
	d := report.Diagnosis
	s.paintChart = func(p painter, r image.Rectangle) {
		paintProfileFrames(p, image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Max.Y-33), report.Frames, d, func(f perf.FrameWork) {
			allocLabel := "Process allocations (estimate)"
			if d.ExactAllocs {
				allocLabel = "Process allocations (exact)"
			}
			rows := []sheetRow{
				{label: "Frame work", note: durationText(f.Work)},
				{label: "Frame budget", note: durationText(d.Budget)},
				{label: "Frame interval", note: durationText(f.Period)},
				{label: "Simulation ticks", note: strconv.Itoa(f.Ticks)},
				{label: allocLabel, note: fmt.Sprintf("%d   ·   %s", f.Allocs, e.profileMB(f.Bytes))},
				{label: "GC pauses", note: fmt.Sprint(f.Pauses)},
			}
			if t := f.Top; t.Calls > 0 {
				rows = append(rows, sheetRow{heading: true, label: "Top system in that frame"},
					sheetRow{label: t.Name, raw: true, note: t.Stage + "   ·   " + durationText(t.Total)},
					sheetRow{label: "Calls", note: strconv.Itoa(t.Calls)}, sheetRow{label: "Longest call", note: durationText(t.PeakCall)})
			}
			detail("Frame details", fmt.Sprintf("#%d   ·   %s", f.Frame, d.Scene), rows)
		})
		paintUsageColumns(p, image.Rect(r.Min.X, r.Max.Y-29, r.Max.X, r.Max.Y), columns, active, ascending, func(i int, asc bool) {
			active, ascending = i, asc
			slices.SortFunc(items, func(a, b perf.SystemCost) int {
				if asc {
					a, b = b, a
				}
				av, bv := systemValues(a), systemValues(b)
				return cmp.Or(cmp.Compare(bv[i], av[i]), cmp.Compare(b.Name, a.Name), cmp.Compare(b.Stage, a.Stage))
			})
			cached = nil
			e.editSheet(s.text)
		})
	}
	s.rows = func(q string) []sheetRow {
		if cached != nil && query == q {
			return cached
		}
		query, cached = q, make([]sheetRow, 0, len(items))
		for i, t := range items {
			if q != "" && !matches(q, t.Name+" "+t.Plugin+" "+t.Stage) {
				continue
			}
			cached = append(cached, sheetRow{id: strconv.Itoa(i), label: t.Name, raw: true, note: t.Stage + "   ·   " + durationText(t.Total), do: func() {
				detail("System timing", t.Name, []sheetRow{
					{label: "Plugin", note: t.Plugin}, {label: "Stage", note: t.Stage},
					{label: "Frames run", note: fmt.Sprintf("%d / %d", t.Frames, d.Frames)},
					{label: "Calls", note: strconv.Itoa(t.Calls)},
					{label: "Total time", note: durationText(t.Total)},
					{label: "Mean per call", note: durationText(t.Total / time.Duration(t.Calls))},
					{label: "Longest call", note: durationText(t.PeakCall)},
					{label: "Per active frame · P50 / P95 / P99", note: percentileText(t.PerFrame)},
					{label: "Peak frame", note: fmt.Sprintf("#%d   ·   %s", t.PeakFrame, durationText(t.Peak))},
					{label: "Cost in slowest frame", note: fmt.Sprintf("#%d   ·   %s", d.WorstFrame, durationText(t.OnWorst))},
				})
			}})
		}
		return cached
	}
	s.paintDetail = func(p painter, r image.Rectangle, row sheetRow, fg uint32) {
		i, _ := strconv.Atoi(row.id)
		t := items[i]
		first := usageColumn(r, 0, len(columns))
		mid := r.Min.Y + r.Dy()/2
		p.own().text(image.Rect(first.Min.X+5, r.Min.Y+1, first.Max.X, mid+2), t.Name, theme.Body, fg, false)
		p.own().text(image.Rect(first.Min.X+5, mid, first.Max.X, r.Max.Y-1), t.Stage+"  ·  "+t.Plugin, theme.Small, theme.Quiet, false)
		values := systemValues(t)
		for j := 1; j < len(columns); j++ {
			label := usageTime(values[j])
			if j == 1 {
				label = strconv.Itoa(t.Calls)
			}
			ink := fg
			if active == j {
				ink = theme.Jade
			}
			p.own().put(usageColumn(r, j, len(columns)).Inset(5), label, theme.Body, ink, active == j, alignRight)
		}
	}
	e.showSheet(s)
}

func systemValues(t perf.SystemCost) [7]int64 {
	return [7]int64{0, int64(t.Calls), int64(t.PerFrame.P50), int64(t.PerFrame.P95), int64(t.PerFrame.P99), int64(t.Peak), int64(t.Total)}
}

func paintProfileFrames(p painter, r image.Rectangle, frames []perf.FrameWork, d *perf.Diagnosis, selectFrame func(perf.FrameWork)) {
	if len(frames) == 0 || r.Dx() <= 0 {
		return
	}
	panel := image.Rect(r.Min.X, r.Min.Y+27, r.Max.X, r.Max.Y)
	p.fill(panel, theme.Coal)
	high := max(d.Budget, d.WorstWork, time.Nanosecond)
	y := func(t time.Duration) int {
		return panel.Max.Y - max(1, int(float64(panel.Dy()-3)*float64(t)/float64(high)))
	}
	info := fmt.Sprintf("#%d – #%d    ·    %s %s", d.First, d.Last, p.e.say("Frame budget"), durationText(d.Budget))
	// A long capture may contain more frames than pixels. Keep the peak
	// of each bin so a single-frame hitch remains visible and selectable.
	bins := min(len(frames), r.Dx())
	for i := range bins {
		from, to := i*len(frames)/bins, (i+1)*len(frames)/bins
		f := frames[from]
		for _, other := range frames[from+1 : to] {
			if other.Work > f.Work {
				f = other
			}
		}
		left := r.Min.X + i*r.Dx()/bins
		right := r.Min.X + (i+1)*r.Dx()/bins
		hit := image.Rect(left, panel.Min.Y, right, panel.Max.Y)
		ink := uint32(theme.Jade)
		if f.Work > d.Budget {
			ink = theme.Orange
		}
		if p.over(hit) {
			ink = theme.Bright
			info = fmt.Sprintf("#%d    ·    %s    ·    %s", f.Frame, durationText(f.Work), f.Top.Name)
		}
		if right > left {
			p.fill(image.Rect(left, y(f.Work), min(right, left+max(1, right-left-1)), panel.Max.Y), ink)
		}
		id := strconv.FormatUint(f.Frame, 10)
		p.register(hit, button{name: "Frame", value: "#" + id + "   ·   " + durationText(f.Work), field: "sheet/profiler-systems/frame/" + id, do: func() { selectFrame(f) }})
	}
	if d.Budget > 0 {
		for x := r.Min.X; x < r.Max.X; x += 6 {
			p.hline(x, min(x+3, r.Max.X), y(d.Budget), theme.Soft)
		}
	}
	mid := r.Min.X + r.Dx()/2
	p.own().text(image.Rect(r.Min.X, r.Min.Y, mid, panel.Min.Y), info, theme.Small, theme.Soft, true)
	p.own().put(image.Rect(mid, r.Min.Y, r.Max.X, panel.Min.Y), "P50 / P95 / P99    ·    "+percentileText(d.Work), theme.Small, theme.Bright, true, alignRight)
}
