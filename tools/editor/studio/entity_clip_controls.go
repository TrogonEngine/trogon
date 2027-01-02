package studio

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/actors/animation/entity"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

func (d *clipDesk) chooseField() {
	d.pause()
	st := d.e.store()
	obj, ok := st.Lookup(d.edit.roots[0].id)
	if !ok {
		return
	}
	back := func() { d.e.showSheet(d.s); d.preview() }
	q := &sheet{name: "animation-field", title: "Animate a component field", ask: "Find a field", back: back, dismiss: back}
	var rows []sheetRow
	for i := range st.Types().Len() {
		ct := st.Types().At(i)
		p := st.Get(obj, ct.ID())
		if p == nil {
			continue
		}
		for _, f := range ct.Schema().Fields {
			if f.Class != core.Authored {
				continue
			}
			val, ok := ct.GetField(p, f.ID)
			if !ok {
				continue
			}
			name := ct.Name()
			index := slices.IndexFunc(d.tracks(), func(t entity.Track) bool { return t.Component == name && t.Field == f.Name })
			rows = append(rows, sheetRow{label: name + "." + f.Name, note: val.String(), mark: index >= 0, do: func() {
				if index >= 0 {
					d.active = index
				} else {
					err := d.change(false, func() {
						d.active = len(d.tracks())
						d.setTracks(append(d.tracks(), entity.Track{Component: name, Field: f.Name, Keys: []entity.Key{{Frame: d.frame, Value: world.AppendJSONValue(nil, val)}}}))
					})
					if err != nil {
						q.problem = sentence(err)
						return
					}
				}
				back()
			}})
		}
	}
	q.rows = func(filter string) []sheetRow {
		var out []sheetRow
		for _, r := range rows {
			if strings.Contains(r.label, strings.ToLower(filter)) {
				out = append(out, r)
			}
		}
		return out
	}
	d.e.showSheet(q)
}

func (d *clipDesk) rows(string) []sheetRow {
	d.s.title = fmt.Sprintf("Object animation   ·   %d / %d", d.frame, d.clip.Frames-1)
	var rows []sheetRow
	add := func(label, note string, fn func()) {
		rows = append(rows, sheetRow{label: label, note: note, do: func() { d.s.problem = ""; fn() }})
	}
	run := func(fn func() error) func() {
		return func() {
			d.pause()
			if err := fn(); err != nil {
				d.s.problem = sentence(err)
			}
		}
	}
	label := "Play"
	if !d.start.IsZero() {
		label = "Pause"
	}
	add(label, "Space", d.toggle)
	add("Go to frame", "Left / Right", func() {
		d.ask("Frame", strconv.Itoa(d.frame), "Frame number", func(v string) error {
			f, err := strconv.Atoi(v)
			if err != nil || f < 0 || f >= d.clip.Frames {
				return errors.New("frame outside the clip")
			}
			d.seek(f)
			return nil
		})
	})
	add("Timing", fmt.Sprintf("%d fps", d.clip.FPS), func() {
		d.ask("Timing", fmt.Sprintf("%d %d", d.clip.FPS, d.clip.Frames), "Frames per second and total frames", func(v string) error {
			var fps, frames int
			if _, err := fmt.Sscan(v, &fps, &frames); err != nil {
				return err
			}
			return d.change(false, func() { d.clip.FPS, d.clip.Frames = fps, frames; d.frame = min(d.frame, frames-1) })
		})
	})
	add("Ping-pong", map[bool]string{true: "On · Return to start", false: "Off · Forward only"}[d.pingPong], func() { d.pause(); d.pingPong = !d.pingPong })
	target := d.targetName()
	if target == "" {
		target = "Main"
	}
	add("Animation target", target, d.chooseTarget)
	add("Gameplay cues", strconv.Itoa(len(d.cues())), d.cueList)
	add("Onion skins", map[bool]string{true: "On", false: "Off"}[d.ghosts], func() { d.ghosts = !d.ghosts })
	add("Drag plane", []string{"View", "XZ", "XY", "YZ"}[d.plane], func() { d.plane = (d.plane + 1) % 4 })
	t := d.track()
	rows = append(rows, sheetRow{label: t.Component + "." + t.Field, heading: true})
	add("Choose field", fmt.Sprintf("%d tracks", len(d.tracks())), d.chooseField)
	if len(d.tracks()) > 1 {
		add("Next track", "", func() { d.active = (d.active + 1) % len(d.tracks()) })
		add("Remove track", "", run(func() error {
			return d.change(false, func() {
				d.setTracks(slices.Delete(d.tracks(), d.active, d.active+1))
				d.active = min(d.active, len(d.tracks())-1)
			})
		}))
	}
	v := d.fields(float64(d.frame))[d.active].Value
	encoded := string(world.AppendJSONValue(nil, v))
	add("Set key", encoded, func() {
		d.ask(t.Field, encoded, "Enter the field value in scene JSON format", func(text string) error { return d.setKey([]byte(text), false) })
	})
	if d.currentKey() >= 0 {
		add("Copy key", "Ctrl+C", run(func() error { return d.copyKeys(false) }))
	}
	add("Copy track keys", "Ctrl+Shift+C", run(func() error { return d.copyKeys(true) }))
	if len(d.e.animationKeys.keys) > 0 {
		add("Paste keys", "Ctrl+V", run(d.pasteKeys))
	}
	if len(t.Keys) > 1 {
		add("Next key", fmt.Sprintf("%d keys", len(t.Keys)), func() {
			f := t.Keys[0].Frame
			for _, k := range t.Keys {
				if k.Frame > d.frame {
					f = k.Frame
					break
				}
			}
			d.seek(f)
		})
	}
	if i := d.currentKey(); i >= 0 {
		if i+1 < len(t.Keys) && curveField(v.Kind()) {
			add("Edit easing curve", "To next key", func() { d.editCurve(i) })
		}
		curr := t.Keys[i].Ease
		if curr == "" {
			curr = "linear"
		}
		add("Easing", curr, run(func() error {
			return d.change(false, func() {
				d.track().Keys[i].Curve = nil
				d.track().Keys[i].Ease = map[string]string{"curve": "linear", "linear": "smooth", "smooth": "hold", "hold": "linear"}[curr]
			})
		}))
		if len(t.Keys) > 1 {
			add("Delete key", "", run(func() error {
				return d.change(false, func() {
					k := d.track()
					k.Keys = slices.Delete(k.Keys, i, i+1)
				})
			}))
		}
	}
	add("Keep variation", "This session", func() {
		d.ask("Variation name", "", "Kept until you close or open a different clip", d.keepVariation)
	})
	d.addReviewRow(add)
	if len(d.variations) > 0 {
		add("Compare variations", strconv.Itoa(len(d.variations)), d.compareVariations)
	}
	if v := d.comparing; v != nil {
		rows = append(rows, sheetRow{label: "Comparing · " + v.name, heading: true})
		if i := d.comparisonTrack(); i >= 0 {
			add("Restore this track", d.variationValue(i), run(func() error { return d.acceptVariation(false) }))
		}
		add("Restore entire variation", fmt.Sprintf("%d tracks", len(v.clip.Tracks)), run(func() error { return d.acceptVariation(true) }))
		add("Discard variation", v.name, func() {
			d.variations = slices.DeleteFunc(d.variations, func(other *clipVariation) bool { return v == other })
			d.comparing = nil
		})
	}
	add("Apply frame to object", "One scene edit", run(d.apply))
	if link := d.link(); link != "" {
		add("Edit attached animation", link, run(func() error { return d.load(link) }))
		add("Detach animation", link, run(func() error { return d.attach(false, true) }))
	}
	add("Open animation", d.file.Name(), func() { d.ask("Open animation", d.file.Name(), "Name under animations/ without .clip", d.load) })
	if d.file.Name() != "" {
		add("Play once on start", d.file.Name(), run(func() error { return d.attach(false, false) }))
		add("Loop on start", d.file.Name(), run(func() error { return d.attach(true, false) }))
		add("Save a copy", "", func() {
			d.ask("Save a copy", "", "New clip name", func(name string) error {
				a := d.file
				if name == a.Name() {
					return errors.New("choose a different name")
				}
				if err := a.Save(d.e.root, name, d.clip, d.e.store().Types()); err != nil {
					return err
				}
				d.file = a
				d.changed = false
				return nil
			})
		})
	}
	return rows
}
