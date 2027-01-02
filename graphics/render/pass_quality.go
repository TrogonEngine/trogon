package render

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// ViewBudget assigns time and visible area to one camera. VisiblePixels
// is its projected footprint on the final output. Zero assumes full
// coverage. Importance scales both budget and footprint, defaulting to one.
type ViewBudget struct {
	Target        time.Duration
	VisiblePixels uint64
	Importance    float32
}

type viewPolicy struct {
	ViewBudget
	scale      float32
	slow, fast int
}

type passQuality struct {
	controller           *DynamicResolution
	reduced              [3]bool
	slow, fast, cooldown int
	candidate            int
}

func (m *frameMonitor) configure(r *Renderer, c MonitorConfig) error {
	if c.FrameBudget > 0 {
		d, err := NewDynamicResolution(r, c.FrameBudget)
		if err != nil {
			return err
		}
		m.quality.controller = d
	}
	if len(c.Views) > 0 {
		if err := r.scalable(); err != nil {
			return err
		}
		if r.sceneScale() > 1 || r.fidelity != nil || r.fsr() || r.adapter.Upscale != nil {
			return fmt.Errorf("render: independent view scales require the built-in half to full scale range")
		}
	}
	m.cfg.Views = slices.Clone(c.Views)
	m.views = make([]viewPolicy, len(c.Views))
	for i, b := range c.Views {
		if b.Target < 0 || b.Importance < 0 || !finite(b.Importance) || b.Importance > 16 {
			return fmt.Errorf("render: invalid budget for view %d", i)
		}
		if b.Importance == 0 {
			b.Importance = 1
		}
		m.views[i] = viewPolicy{ViewBudget: b, scale: 1}
	}
	return nil
}

func (v *viewPolicy) limit(w, h uint32) float32 {
	if v.VisiblePixels == 0 || w == 0 || h == 0 {
		return 1
	}
	ratio := float64(v.VisiblePixels) * float64(v.Importance) / (float64(w) * float64(h))
	return float32(min(1, max(.5, math.Ceil(math.Sqrt(ratio)*scaleSteps)/scaleSteps)))
}

func (v *viewPolicy) update(cost time.Duration) {
	if v.Target <= 0 || cost <= 0 {
		return
	}
	ratio := float64(cost) / float64(v.Target) / float64(v.Importance)
	if ratio > 1.05 {
		v.slow++
	} else {
		v.slow = 0
	}
	if ratio < .7 {
		v.fast++
	} else {
		v.fast = 0
	}
	if v.slow >= 4 {
		v.scale = max(.5, v.scale-1.0/scaleSteps)
		v.slow = 0
	}
	if v.fast >= 16 {
		v.scale = min(1, v.scale+1.0/scaleSteps)
		v.fast = 0
	}
}

func (r *Renderer) independentScale(i int) bool {
	return r.monitor != nil && i >= 0 && i < len(r.monitor.views) &&
		(r.monitor.views[i].Target > 0 || r.monitor.views[i].VisiblePixels > 0)
}

// ViewScale returns the scene fraction for the requested projected size.
func (r *Renderer) ViewScale(i int, w, h uint32) float32 {
	if r.independentScale(i) {
		v := &r.monitor.views[i]
		return min(v.scale, v.limit(w, h))
	}
	return r.sceneScale()
}

func (r *Renderer) reduced(i int) bool { return r.monitor != nil && r.monitor.quality.reduced[i] }

// Apply the footprint cap on every resize. Slots retain their own histories
// and are invalidated independently when the chosen fraction changes.
func (r *Renderer) beginViewScale(i int, v *gfx.View) {
	t := r.slot(i)
	if !r.independentScale(i) {
		// A removed policy must give its allocation back to the global scale.
		if t.renderScale != 0 {
			if t.renderScale != r.sceneScale() && t.depth != 0 {
				r.rescaleTargets(t, t.renderScale)
			}
			t.renderScale = 0
		}
		return
	}
	old := t.renderScale
	if old == 0 {
		old = r.sceneScale()
	}
	w, h := r.plannedSize(i, v)
	r.viewScale = r.ViewScale(i, w, h)
	if old != r.viewScale && t.depth != 0 {
		r.rescaleTargets(t, old)
	}
	t.renderScale = r.viewScale
}

const (
	budgetCloud = iota
	budgetShadow
	budgetLiquid
)

func (m *frameMonitor) update(r *Renderer, p *gfx.FramePacket, f *monitoredFrame) {
	var spend [3]time.Duration
	var secondary time.Duration
	for _, s := range f.samples {
		if s.View > 0 {
			secondary += s.GPU
			continue
		}
		switch s.Name {
		case "clouds", "cloud-draw":
			spend[budgetCloud] += s.GPU
		case "shadows":
			spend[budgetShadow] += s.GPU
		case "liquid":
			spend[budgetLiquid] += s.GPU
		}
	}
	for i := range m.views {
		var cost time.Duration
		for _, s := range f.samples {
			if s.View == i {
				cost += s.GPU
			}
		}
		m.views[i].update(cost)
	}
	if m.quality.controller == nil || len(p.Views) == 0 || f.scale != r.sceneScale() || f.size != [2]uint32{p.Views[0].Width, p.Views[0].Height} {
		return
	}
	m.quality.adjust(r, max(0, f.result.GPU-secondary), spend)
}

func (q *passQuality) adjust(r *Renderer, total time.Duration, spend [3]time.Duration) {
	if q.cooldown > 0 {
		q.cooldown--
		return
	}
	budget := q.controller.budget
	winner := -1
	for i, d := range spend {
		if !q.reduced[i] && d >= budget/8 && (winner < 0 || d > spend[winner]) {
			winner = i
		}
	}
	if winner != q.candidate {
		q.candidate = winner
		q.slow = 0
	}
	if total > budget && winner >= 0 {
		q.slow++
		q.fast = 0
		if q.slow >= 4 {
			q.reduced[winner] = true
			q.cooldown = 6
			q.slow = 0
			r.invalidate()
		}
		return
	}
	q.slow = 0
	if total > 0 && total < budget*7/10 {
		q.fast++
	} else {
		q.fast = 0
	}
	if q.fast >= 20 {
		for i, off := range q.reduced {
			if off {
				q.reduced[i] = false
				q.fast = 0
				q.cooldown = 8
				r.invalidate()
				return
			}
		}
	}
	if total > 0 {
		if _, err := q.controller.Update(total); err != nil {
			r.log.Warn("render: pass budget scale", "err", err)
		}
	}
}

// PassReductions exposes active quality reductions without inspecting the GPU.
func (r *Renderer) PassReductions() (clouds, shadows, liquids bool) {
	return r.reduced(budgetCloud), r.reduced(budgetShadow), r.reduced(budgetLiquid)
}
