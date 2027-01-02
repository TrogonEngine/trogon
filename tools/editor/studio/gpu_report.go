package studio

import (
	"fmt"
	"image"
	"time"

	"github.com/trogonengine/trogon/graphics/render"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

type frameReport struct {
	inspect       *pixelInspector
	owner         *render.Renderer
	open, waiting bool
	page          int
	shadows       render.ShadowCacheStats
	probes        int
	gi            bool
	rows          []render.PassSample
	err           error
}

func (e *studio) canCaptureFrame() bool {
	r, _ := e.graphics.(*render.Renderer)
	return r != nil && e.viewIndex() == 0 && e.play == nil && e.game.host == nil && e.conflict == nil && e.compare.run == nil
}

func (e *studio) captureFrame() {
	if !e.canCaptureFrame() || e.frameReport.waiting {
		return
	}
	r := e.graphics.(*render.Renderer)
	v := &e.frameReport
	*v = frameReport{owner: r, open: true, waiting: true}
	err := r.CaptureNextFrame(func(samples []render.PassSample, err error) {
		if v.owner != r {
			return
		}
		v.rows, v.err, v.waiting = samples, err, false
		v.shadows = r.ShadowCacheStats()
		v.probes, v.gi = r.GIProgress()
		e.painted = image.Point{}
	})
	if err != nil {
		v.err, v.waiting = err, false
	}
	e.painted = image.Point{}
}

func (e *studio) closeFrameReport() {
	v := &e.frameReport
	if v.waiting {
		_ = v.owner.CaptureNextFrame(nil)
	}
	*v = frameReport{}
	e.painted = image.Point{}
}

func passDuration(d time.Duration) string {
	if d > 0 && d < 10*time.Microsecond {
		return "<0.01"
	}
	return fmt.Sprintf("%.2f", d.Seconds()*1000)
}

func passCells(s render.PassSample) []string {
	gpu := "—"
	if s.GPUIntervals > 0 {
		gpu = passDuration(s.GPU)
	}
	name := s.Name
	if s.View >= 0 {
		name = fmt.Sprintf("%d · %s", s.View+1, name)
	}
	return []string{name, gpu, passDuration(s.Encode), fmt.Sprint(s.Draws), fmt.Sprint(s.Dispatches), fmt.Sprint(s.UploadBytes),
		fmt.Sprintf("%.1f", float64(s.LiveBytes)/(1<<20)), fmt.Sprint(s.PipelineHits), passDuration(s.Wait), pageCounts(s.Residency)}
}

// Durations are sums of instrumented intervals. Untimed stages and overlap
// prevent this from being used as a measurement of presented FPS.
func (v *frameReport) summary() (string, bool) {
	var gpu, encode, peak time.Duration
	var timed int
	var name string
	for _, s := range v.rows {
		encode += s.Encode
		if s.GPUIntervals == 0 {
			continue
		}
		timed++
		gpu += s.GPU
		if s.GPU > peak {
			peak, name = s.GPU, s.Name
		}
	}
	note := "GPU timing unavailable"
	if timed > 0 {
		note = fmt.Sprintf("GPU %s / 16.67 ms (%d/%d timed) · %s %s ms", passDuration(gpu), timed, len(v.rows), name, passDuration(peak))
	}
	note += fmt.Sprintf(" · Encode %s ms · Shadows %d drawn, %d reused", passDuration(encode), v.shadows.Rendered, v.shadows.Reused)
	if v.gi {
		note += fmt.Sprintf(" · GI %d pending", v.probes)
	}
	return note, gpu > time.Second/60
}

func (e *studio) paintFrameReport(p painter) {
	v := &e.frameReport
	w, h := p.size.X, p.size.Y
	p.fill(image.Rectangle{Max: p.size}, theme.Coal)
	if v.inspect != nil {
		v.inspect.paint(p)
		return
	}
	p.button(image.Rect(w-380, 14, w-250, 46), action{label: "Inspect pixels", off: v.waiting}, button{field: "gpu/inspect", do: func() { v.inspect = &pixelInspector{queued: true} }})
	p.help(p.text(image.Rect(20, 8, w-420, 54), "Viewport GPU passes", 18, theme.Bright, true)+6, 31, "GPU passes")
	p.button(image.Rect(w-237, 14, w-120, 46), action{label: "Capture", key: "R", primary: true, off: v.waiting}, button{field: "gpu/again", do: e.captureFrame})
	p.button(image.Rect(w-108, 14, w-16, 46), action{label: "Close", key: "Esc"}, button{field: "gpu/close", do: e.closeFrameReport})
	note := ""
	tint := uint32(theme.Quiet)
	switch {
	case v.waiting:
		note = "Waiting for the next viewport frame…"
	case v.err != nil:
		note = v.err.Error()
		tint = theme.Warn
	case len(v.rows) == 0:
		note = "No viewport passes were recorded."
	default:
		var over bool
		note, over = v.summary()
		if over {
			tint = theme.Warn
		}
	}
	p.text(image.Rect(20, 52, w-16, 80), note, theme.Small, tint, false)
	head := []string{"View / pass", "GPU ms", "CPU ms", "Draws", "Dispatch", "Upload B", "Live MiB", "Hits", "Wait ms", "Pages"}
	row := func(y int, cells []string, header bool) {
		ink := uint32(theme.Bright)
		if header {
			ink = theme.Jade
			p.fill(image.Rect(12, y, w-12, y+26), theme.Rail)
		}
		x := 16
		weights := []int{24, 8, 8, 7, 8, 10, 9, 6, 8, 12}
		for i, c := range cells {
			edge := x + (w-32)*weights[i]/100
			a := alignRight
			if i == 0 {
				a = alignLeft
			}
			p.put(image.Rect(x+3, y, edge-3, y+26), c, theme.Small, ink, header, a)
			x = edge
		}
	}
	row(87, head, true)
	n := max(1, (h-182)/26)
	pages := max(1, (len(v.rows)+n-1)/n)
	v.page = min(pages-1, max(0, v.page))
	first := v.page * n
	for i, s := range v.rows[first:min(first+n, len(v.rows))] {
		y := 115 + i*26
		row(y, passCells(s), false)
		counts := s.Residency
		total := counts.Resident + counts.Pending + counts.Denied + counts.Evicted
		if total > 0 {
			x := 16 + (w-32)*88/100
			start := x
			for j, count := range []int{counts.Resident, counts.Pending + counts.Denied, counts.Evicted} {
				width := (w - 16 - start) * count / total
				if count > 0 {
					width = max(1, width)
					p.fill(image.Rect(x, y+23, x+width, y+26), []uint32{theme.Jade, theme.Warn, theme.Quiet}[j])
					x += width
				}
			}
		}
	}
	p.hline(16, w-16, h-58, theme.Seam)
	p.text(image.Rect(20, h-51, w-235, h-6), fmt.Sprintf("Page %d of %d   ·   Pages show resident / missing / evicted. A dash means no timing.", v.page+1, pages), theme.Small, theme.Quiet, false)
	p.button(image.Rect(w-210, h-46, w-111, h-14), action{label: "Previous", off: v.page == 0}, button{field: "gpu/previous", do: func() { v.page-- }})
	p.button(image.Rect(w-101, h-46, w-16, h-14), action{label: "Next", off: v.page+1 >= pages}, button{field: "gpu/next", do: func() { v.page++ }})
}

func pageCounts(s render.Residency) string {
	if s == (render.Residency{}) {
		return "—"
	}
	return fmt.Sprintf("%d/%d/%d", s.Resident, s.Pending+s.Denied, s.Evicted)
}
