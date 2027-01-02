package studio

import (
	"fmt"
	"image"
	"time"

	"github.com/trogonengine/trogon/graphics/render"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// frameStats measures the frames that the view draws anyway. It asks for
// none of its own: while nothing moves, the numbers stay as they are.
type frameStats struct {
	on    bool
	owner *render.Renderer // has the profiler

	begin time.Time // of the frame being drawn
	draws int
	last  time.Time // when the last frame was done

	work, gap    time.Duration // summed over frames and gaps
	frames, gaps int
	shownAt      time.Time
	text         [3][2]string
}

const (
	statsEvery = 250 * time.Millisecond
	// Frames further apart than this were not drawn one after the other.
	statsPause = 200 * time.Millisecond
)

func (e *studio) toggleStats() {
	s := &e.stats
	if s.owner != nil {
		s.owner.SetPassProfiler(nil)
	}
	*s = frameStats{on: !s.on}
	e.status = "Frame time is off"
	if s.on {
		e.status = "Frame time is on"
	}
	e.redraw()
}

// beginStats runs before the renderer draws.
func (e *studio) beginStats(r *render.Renderer, now time.Time) {
	s := &e.stats
	if !s.on || r == nil || e.frameReport.open {
		if s.owner != nil && !e.frameReport.open {
			s.owner.SetPassProfiler(nil)
			s.owner = nil
		}
		return
	}
	if s.owner != r {
		s.owner = r
		r.SetPassProfiler(func(p render.PassSample) { s.draws += p.Draws })
	}
	s.begin, s.draws = now, 0
}

// endStats runs after the renderer drew and before the panels do, so that
// new numbers are part of this very frame.
func (e *studio) endStats(now time.Time) {
	s := &e.stats
	if !s.on || s.begin.IsZero() || s.draws == 0 {
		return // only the panels were drawn
	}
	s.work += now.Sub(s.begin)
	s.frames++
	if d := now.Sub(s.last); !s.last.IsZero() && d < statsPause {
		s.gap += d
		s.gaps++
	}
	s.last, s.begin = now, time.Time{}
	if now.Sub(s.shownAt) < statsEvery {
		return
	}
	text := [3][2]string{{"Frame", "still"}, {"CPU", milliseconds(s.work / time.Duration(s.frames))}, {"Draw calls", fmt.Sprint(s.draws)}}
	if s.gaps > 0 {
		gap := s.gap / time.Duration(s.gaps)
		text[0][1] = fmt.Sprintf("%s  %.0f fps", milliseconds(gap), float64(time.Second)/float64(max(gap, 1)))
	}
	s.shownAt, s.work, s.gap, s.frames, s.gaps = now, 0, 0, 0, 0
	if text != s.text {
		s.text = text
		e.painted = image.Point{}
	}
}

func milliseconds(d time.Duration) string {
	return fmt.Sprintf("%.1f ms", float64(d)/float64(time.Millisecond))
}

// paintStats draws the numbers under the View button.
func (e *studio) paintStats(p painter) {
	s := &e.stats
	if !s.on || e.flat || e.game.host != nil || e.logicCanvas() {
		return
	}
	v := e.viewRect(p.size)
	r := image.Rect(v.Min.X+16, v.Min.Y+52, v.Min.X+16+184, v.Min.Y+52+70)
	if v.Dx() < 240 || v.Dy() < 150 {
		return
	}
	p.box(r, 6, theme.Coal, theme.Seam)
	for i, row := range s.text {
		y := r.Min.Y + 5 + 20*i
		line := image.Rect(r.Min.X+10, y, r.Max.X-10, y+20)
		label := []string{"Frame", "CPU", "Draw calls"}[i]
		p.text(line, label, theme.Small, theme.Quiet, false)
		p.put(line, row[1], theme.Small, theme.Bright, true, alignRight)
	}
}
