package studio

import (
	"errors"
	"fmt"
	"image/color"
	"slices"
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/presentation/motion"
)

func (m *motionDesk) rows(string) []sheetRow {
	l := m.active()
	current := l.At(m.frame)
	m.s.title = fmt.Sprintf("Motion graphics   ·   %d / %d   ·   %d fps", m.frame, m.doc.Frames-1, m.doc.FPS)
	var rows []sheetRow
	row := func(label, note string, fn func()) {
		rows = append(rows, sheetRow{label: label, note: note, do: func() { m.pause(); m.s.problem = ""; fn() }})
	}
	edit := func(label, note string, fn func() error) {
		row(label, note, func() {
			if err := m.change(fn); err != nil {
				m.s.problem = err.Error()
			}
		})
	}
	ask := func(title, hint, value string, fn func(string) error) {
		row(title, "", func() { m.ask(title, hint, value, fn) })
	}
	heading := func(label string) { rows = append(rows, sheetRow{label: label, heading: true}) }
	title := l.Kind
	if l.Kind == "text" {
		title += "   " + l.Text
	}
	if l.Hidden {
		title += "   ·   hidden"
	}
	if l.Locked {
		title += "   ·   locked"
	}
	row(fmt.Sprintf("Layer %d / %d   ·   Next layer", m.index+1, len(m.doc.Layers)), title, func() { m.index = (m.index + 1) % len(m.doc.Layers) })
	if !l.Locked {
		heading(fmt.Sprintf("Transform    ·    %d keys", len(l.Keys)))
		ask("Set a transform key", "X  Y  scale  degrees  opacity", fmt.Sprintf("%g %g %g %g %g", current.X, current.Y, current.Scale, current.Rotation, current.Opacity), func(v string) error {
			k := current
			if _, err := fmt.Sscan(v, &k.X, &k.Y, &k.Scale, &k.Rotation, &k.Opacity); err != nil {
				return err
			}
			return m.change(func() error { m.active().Set(k); return nil })
		})
		if slices.ContainsFunc(l.Keys, func(k motion.Key) bool { return k.Frame == m.frame }) {
			curves := []motion.Ease{motion.Linear, motion.Smooth, motion.EaseIn, motion.EaseOut, motion.Hold}
			names := []string{"Linear", "Smooth", "Ease in", "Ease out", "Hold"}
			i := slices.Index(curves, current.Ease)
			edit("Change easing", names[i]+"   ·   to next key", func() error {
				current.Ease = curves[(i+1)%len(curves)]
				m.active().Set(current)
				return nil
			})
			ask("Move key to frame", "Choose an unoccupied frame", "", func(v string) error {
				f, err := strconv.Atoi(v)
				if err != nil {
					return errors.New("enter a frame number")
				}
				return m.change(func() error {
					if err := m.active().Move(m.frame, f, m.doc.Frames); err != nil {
						return err
					}
					m.frame = f
					return nil
				})
			})
			if len(l.Keys) > 1 {
				edit("Delete key", "", func() error { return m.active().Delete(m.frame) })
			}
		} else {
			edit("Insert key here", "Keep the current transform", func() error { m.active().Set(current); return nil })
		}
	}
	heading("Timeline")
	row("Previous key", "Shift + Left", func() { m.seek(l.Adjacent(m.frame, false)) })
	row("Next key", "Shift + Right", func() { m.seek(l.Adjacent(m.frame, true)) })
	row("Next frame", "Right", func() { m.seek(m.frame + 1) })
	row("Previous frame", "Left", func() { m.seek(m.frame - 1) })
	ask("Go to frame", fmt.Sprintf("Choose 0 to %d", m.doc.Frames-1), "", func(v string) error {
		f, err := strconv.Atoi(v)
		if err != nil || f < 0 || f >= m.doc.Frames {
			return errors.New("outside the timeline")
		}
		m.seek(f)
		return nil
	})
	heading("Layer")
	edit(map[bool]string{true: "Unlock layer", false: "Lock layer"}[l.Locked], "", func() error { m.active().Locked = !m.active().Locked; return nil })
	edit(map[bool]string{true: "Show layer", false: "Hide layer"}[l.Hidden], "Affects preview and export", func() error { m.active().Hidden = !m.active().Hidden; return nil })
	if !l.Locked {
		if l.Kind == "text" {
			ask("Edit title", "One line", l.Text, func(v string) error { return m.change(func() error { m.active().Text = v; return nil }) })
			ask("Text size", "Pixel size from 1 to 512", strconv.Itoa(l.Size), func(v string) error {
				n, err := strconv.Atoi(v)
				if err != nil {
					return errors.New("enter a number")
				}
				return m.change(func() error { m.active().Size = n; return nil })
			})
		}
		if l.Kind != "image" {
			c := l.Color
			ask("Layer colour", "Hex RGB or RGBA", fmt.Sprintf("#%02X%02X%02X%02X", c.R, c.G, c.B, c.A), func(v string) error {
				hex := strings.TrimPrefix(strings.TrimSpace(v), "#")
				if len(hex) == 6 {
					hex += "ff"
				}
				n, err := strconv.ParseUint(hex, 16, 32)
				if len(hex) != 8 || err != nil {
					return errors.New("enter six or eight hexadecimal digits")
				}
				return m.change(func() error {
					m.active().Color = color.NRGBA{R: byte(n >> 24), G: byte(n >> 16), B: byte(n >> 8), A: byte(n)}
					return nil
				})
			})
		}
		for _, dir := range []int{1, -1} {
			i, j := m.index, m.index+dir
			if j < 0 || j >= len(m.doc.Layers) || m.doc.Layers[j].Locked {
				continue
			}
			edit(map[int]string{1: "Bring forward", -1: "Send backward"}[dir], "", func() error {
				layers := m.doc.Layers
				layers[i], layers[j] = layers[j], layers[i]
				m.index = j
				return nil
			})
		}
		if len(m.doc.Layers) > 1 {
			edit("Remove active layer", "", func() error {
				m.doc.Layers = slices.Delete(m.doc.Layers, m.index, m.index+1)
				m.index = min(m.index, len(m.doc.Layers)-1)
				return nil
			})
		}
	}
	edit("Duplicate layer", "", func() error {
		copy := m.active().Clone()
		copy.Locked = false
		copy.Parameter = ""
		m.index++
		m.doc.Layers = slices.Insert(m.doc.Layers, m.index, copy)
		return nil
	})
	heading("Insert")
	for _, kind := range []string{"text", "box", "path", "image"} {
		note := map[string]string{"text": "One line", "box": "Width and height", "path": "Polygon XY pairs in canvas pixels", "image": "Project PNG path, e.g. assets/logo.png"}[kind]
		ask("Add "+kind, note, "", func(v string) error { return m.addLayer(kind, v) })
	}
	heading("Game playback")
	if !l.Locked {
		row("Layer parameter", l.Parameter, func() {
			m.ask("Layer parameter", "Unique name for the game. Clear it to remove the parameter.", l.Parameter, func(v string) error {
				return m.change(func() error { m.active().Parameter = strings.TrimSpace(v); return nil })
			})
		})
	}
	cue := m.doc.EventAt(m.frame)
	row("Event at this frame", cue, func() {
		m.ask("Event at this frame", "Name sent when the game reaches this frame. Clear it to remove the event.", cue, func(v string) error {
			return m.change(func() error { return m.doc.SetEvent(m.frame, strings.TrimSpace(v)) })
		})
	})
	if len(m.doc.Events) > 0 {
		next := m.doc.Events[0]
		for _, ev := range m.doc.Events {
			if ev.Frame > m.frame {
				next = ev
				break
			}
		}
		row("Next event", fmt.Sprintf("%s   ·   %d", next.Name, next.Frame), func() { m.seek(next.Frame) })
	}
	ask("Publish for game", "Write motion/<name>.motion for Go preview and builds. Use a new name for a copy.", m.asset.Name(), func(v string) error {
		if err := m.asset.Publish(m.e.root, strings.TrimSpace(v), m.doc); err != nil {
			return err
		}
		m.e.status = "Published motion/" + m.asset.Name() + ".motion"
		return nil
	})
	ask("Open game composition", "Enter a name from motion/. Undo restores the current canvas.", m.asset.Name(), func(v string) error {
		a, doc, err := project.OpenMotion(m.e.root, strings.TrimSpace(v))
		if err != nil {
			return err
		}
		if err := m.change(func() error { m.doc = doc; m.frame, m.index = 0, 0; return nil }); err != nil {
			return err
		}
		m.asset = a
		return nil
	})
	heading("Canvas and export")
	ask("Canvas settings", "Width  height  fps  total frames. Existing positions stay in pixels.", fmt.Sprintf("%d %d %d %d", m.doc.Width, m.doc.Height, m.doc.FPS, m.doc.Frames), m.settings)
	row("Undo", "Ctrl+Z", func() { m.restore(false) })
	row("Redo", "Ctrl+Y", func() { m.restore(true) })
	row("Save motion.json", "Ctrl+S", m.saveClose)
	for _, kind := range []string{"still", "sequence", "webm", "mp4"} {
		row("Save and export "+kind, "", func() { m.export(kind) })
	}
	return rows
}

func (m *motionDesk) addLayer(kind, value string) error {
	l := motion.Layer{Kind: kind, Size: 60, Color: color.NRGBA{R: 255, G: 255, B: 255, A: 255}, Keys: []motion.Key{{Frame: m.frame, X: float64(m.doc.Width) / 2, Y: float64(m.doc.Height) / 2, Opacity: 1, Scale: 1}}}
	switch kind {
	case "text":
		l.Text = value
	case "image":
		l.File = value
	case "box":
		if _, err := fmt.Sscan(value, &l.Width, &l.Height); err != nil {
			return err
		}
	case "path":
		l.Width, l.Height = m.doc.Width, m.doc.Height
		fields := strings.Fields(value)
		if len(fields)%2 != 0 {
			return errors.New("pair each X with a Y")
		}
		for i := 0; i < len(fields); i += 2 {
			var p [2]float32
			if _, err := fmt.Sscan(fields[i]+" "+fields[i+1], &p[0], &p[1]); err != nil {
				return err
			}
			l.Path = append(l.Path, p)
		}
	}
	return m.change(func() error { m.doc.Layers = append(m.doc.Layers, l); m.index = len(m.doc.Layers) - 1; return nil })
}
