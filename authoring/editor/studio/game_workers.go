package studio

import (
	"fmt"
	"image"
	"math"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/internal/framepipe"
	"github.com/trogonengine/trogon/authoring/editor/internal/gamepreview"
	"github.com/trogonengine/trogon/authoring/editor/preview/control"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

const workerMiB = 1 << 20

type workerPanel struct {
	pid      int
	rows     []control.Status
	selected int
	rss, vm  uint64
	notice   string
}

func (p *workerPanel) selectRow(i int) {
	p.selected = i
	row := p.rows[i]
	p.rss, p.vm = row.ResidentLimit, row.VirtualLimit
	p.notice = ""
}

func (p *workerPanel) sync(status gamepreview.Status) {
	rows := status.Workers
	if len(rows) == 0 {
		*p = workerPanel{}
		return
	}
	if p.pid != status.PID || p.selected >= len(p.rows) || p.selected >= len(rows) {
		*p = workerPanel{pid: status.PID, rows: rows}
		p.selectRow(0)
		return
	}
	prev, next := p.rows[p.selected], rows[p.selected]
	p.rows = rows
	if prev.ID != next.ID || prev.Generation != next.Generation || prev.PID != next.PID || prev.ResidentLimit != next.ResidentLimit || prev.VirtualLimit != next.VirtualLimit || next.Building || next.Ready {
		p.selectRow(p.selected)
	}
}

func (p *workerPanel) command(action uint32) framepipe.Command {
	s := p.rows[p.selected]
	c := framepipe.Command{Slot: uint32(p.selected + 1), Action: action, PID: s.PID, Generation: s.Generation}
	if action == framepipe.Limits {
		c.Resident, c.Virtual = p.rss, p.vm
	}
	return c
}

func workerState(w control.Status) (string, uint32) {
	switch {
	case w.Building:
		return "Building", theme.Orange
	case w.Ready:
		return "Restoring", theme.Orange
	case w.PID == 0:
		return "Stopped", theme.Danger
	case w.Problem != "":
		return "Kept active", theme.Warn
	default:
		return "Running", theme.Jade
	}
}

func workerLimit(n uint64) string {
	if n == 0 {
		return "Off"
	}
	if n%workerMiB == 0 {
		return fmt.Sprintf("%d MiB", n/workerMiB)
	}
	return fmt.Sprintf("%.2f MiB", float64(n)/workerMiB)
}

func (e *studio) paintWorkers(p painter, dock image.Rectangle) {
	m := &e.game.workers
	n := len(m.rows)
	if n == 0 {
		return
	}
	y := p.panel(dock, "Live plugins", fmt.Sprintf("%d registered", n)) + 6
	x, z := dock.Min.X+pad, dock.Max.X-pad
	half := (x + z) / 2
	// Leave enough space below the visible page for the controls at 960x600.
	perPage := max(2, min(6, (dock.Dy()-480)/rowH))
	start := m.selected / perPage * perPage
	for i := start; i < min(n, start+perPage); i++ {
		row := m.rows[i]
		note, tint := workerState(row)
		p.row(image.Rect(x-6, y, z+6, y+rowH), entryRow{label: row.ID, note: note, noteTint: tint, selected: i == m.selected}, button{field: "worker/select/" + row.ID, do: func() {
			if i < len(m.rows) && m.rows[i].ID == row.ID {
				m.selectRow(i)
			}
		}})
		y += rowH
	}
	if n > perPage {
		for side, delta := range []int{-1, 1} {
			left, right := x, half-3
			if side == 1 {
				left, right = half+3, z
			}
			target := start + delta*perPage
			p.button(image.Rect(left, y+4, right, y+30), action{label: []string{"Previous", "Next"}[side], off: target < 0 || target >= n}, button{field: fmt.Sprintf("worker/page/%d", delta), do: func() {
				if target >= 0 && target < len(m.rows) {
					m.selectRow(target)
				}
			}})
		}
		y += 34
	}
	s := m.rows[m.selected]
	note, tint := workerState(s)
	y = p.section(dock, y+4, "Process", note)
	pid := "—"
	if s.PID != 0 {
		pid = fmt.Sprint(s.PID)
	}
	if dock.Dy() < 480+2*rowH {
		y = p.pair(x, z, y, "PID / generation", fmt.Sprintf("%s / %d", pid, s.Generation), tint)
	} else {
		y = p.pair(x, z, y, "PID", pid, tint)
		y = p.pair(x, z, y, "Generation", fmt.Sprint(s.Generation), theme.Soft)
	}
	duration := "—"
	if s.Build > 0 {
		duration = s.Build.Round(time.Millisecond).String()
	}
	y = p.pair(x, z, y, "Build + start", duration, theme.Soft)
	y = p.section(dock, y+4, "Memory", "MiB")
	rss, peak := "Not sampled", "—"
	if s.Sampled {
		rss = fmt.Sprintf("%.1f", float64(s.Resident)/workerMiB)
		peak = fmt.Sprintf("%.1f", float64(s.Peak)/workerMiB)
	}
	y = p.pair(x, z, y, "Resident", rss, theme.Bright)
	y = p.pair(x, z, y, "Peak", peak, theme.Soft)
	if s.Sampled && s.ResidentLimit > 0 {
		ratio := float64(s.Resident) / float64(s.ResidentLimit)
		c := uint32(theme.Jade)
		if ratio >= .85 {
			c = theme.Warn
		}
		if ratio >= 1 {
			c = theme.Danger
		}
		p.fill(image.Rect(x, y+5, z, y+9), theme.Seam)
		p.fill(image.Rect(x, y+5, x+int(float64(z-x)*min(1, ratio)), y+9), c)
	}
	y += 18
	busy := s.Building || s.Ready
	base := "worker/" + s.ID + "/"
	pending := m.rss != s.ResidentLimit || m.vm != s.VirtualLimit
	invalid := m.vm != 0 && m.rss > m.vm
	if s.CanLimit {
		for _, field := range []struct {
			label              string
			value              *uint64
			increment, initial uint64
		}{
			{"Resident budget", &m.rss, 32 * workerMiB, 64 * workerMiB},
			{"Virtual ceiling", &m.vm, 128 * workerMiB, 2048 * workerMiB},
		} {
			p.text(image.Rect(x, y, z, y+19), field.label, theme.Small, theme.Quiet, false)
			y += 20
			var buttons [2]button
			for k, delta := range []int{-1, 1} {
				buttons[k] = button{field: base + field.label, step: delta, disabled: busy || delta < 0 && *field.value == 0, do: func() {
					if i := m.selected; i >= len(m.rows) || m.rows[i].ID != s.ID || m.rows[i].Generation != s.Generation {
						return
					}
					v := *field.value
					switch {
					case delta < 0:
						v -= min(v, field.increment)
					case v == 0:
						v = field.initial
					case v < math.MaxInt64-field.increment:
						v += field.increment
					}
					*field.value = v
					m.notice = ""
				}}
			}
			var pair *[2]button
			if !busy {
				pair = &buttons
			}
			value := workerLimit(*field.value)
			if field.value == &m.vm && m.vm == 0 {
				value = "Inherited"
			}
			p.stepNumber(image.Rect(x, y, z, y+ctlH), "", value, theme.Soft, pair, number{name: field.label, unit: "MiB",
				now: float64(*field.value) / workerMiB, hi: math.MaxInt64/workerMiB - 1, set: func(v float64) error {
					if i := m.selected; i >= len(m.rows) || m.rows[i].ID != s.ID || m.rows[i].Generation != s.Generation {
						return nil
					}
					*field.value, m.notice = uint64(math.Round(v*workerMiB)), ""
					return nil
				}})
			y += ctlH + 6
		}
	} else {
		y = p.paragraph(x, z, y, "Memory limits require Linux.", theme.Quiet, 2) + 6
	}
	send := func(action uint32) func() {
		cmd, pid := m.command(action), m.pid
		return func() {
			if e.game.host == nil || !e.game.host.Control(pid, s.ID, cmd) {
				m.notice = "Worker changed. Try again."
				return
			}
			m.selectRow(m.selected)
		}
	}
	y += 4
	if pending {
		p.button(image.Rect(x, y, half-3, y+ctlH), action{label: "Reset"}, button{field: base + "reset", do: func() {
			if m.selected < len(m.rows) {
				m.selectRow(m.selected)
			}
		}})
		p.button(image.Rect(half+3, y, z, y+ctlH), action{label: "Apply", primary: true, off: busy || invalid}, button{field: base + "apply", do: send(framepipe.Limits)})
	} else {
		label := "Rebuild plugin"
		if s.PID == 0 {
			label = "Rebuild and start"
		}
		p.button(image.Rect(x, y, z, y+ctlH), action{label: label, off: busy}, button{field: base + "rebuild", do: send(framepipe.Rebuild)})
	}
	y += ctlH + 9
	msg, c := s.Problem, uint32(theme.Warn)
	switch {
	case invalid:
		msg = "Resident budget exceeds virtual ceiling."
	case m.notice != "":
		msg = m.notice
	case pending:
		msg = "Apply rebuilds only this plugin."
	case msg == "":
		msg = "Save its Go source to reload."
		c = theme.Quiet
	}
	p.paragraph(x, z, y, msg, c, max(0, (dock.Max.Y-y-4)/17))
}
