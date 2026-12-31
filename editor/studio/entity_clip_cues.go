package studio

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"

	"github.com/trogonengine/trogon/animation/entity"
)

func (d *clipDesk) cueList() {
	d.pause()
	back := func() { d.e.showSheet(d.s); d.preview() }
	s := &sheet{name: "clip-cues", title: "Gameplay cues", note: "Select a cue to edit it. Select a trace entry to see its pose.", back: back}
	rows := []sheetRow{{label: "Add cue", note: fmt.Sprintf("Frame %d", d.frame), do: func() {
		d.ask("Cue name", "", "Name received by Go game rules", func(name string) error {
			return d.change(false, func() { d.clip.Cues = append(d.clip.Cues, entity.Cue{Frame: d.frame, Name: name}) })
		})
	}}}
	for i, c := range d.clip.Cues {
		rows = append(rows, sheetRow{label: c.Name, id: fmt.Sprintf("cue-%d", i), note: fmt.Sprintf("Frame %d", c.Frame), do: func() { d.editCue(i) }})
	}
	for _, loop := range []bool{false, true} {
		label := "Cue trace · Play once"
		if loop {
			label = "Cue trace · One loop"
		}
		rows = append(rows, sheetRow{label: label, heading: true})
		for i, ev := range d.bound.Trace(entity.Playback{Loop: loop, PingPong: d.pingPong}) {
			note := fmt.Sprintf("Frame %d", ev.Frame)
			if ev.Reverse {
				note += " · Return"
			}
			rows = append(rows, sheetRow{label: ev.Name, id: fmt.Sprintf("trace-%t-%d", loop, i), note: note, do: func() { back(); d.seek(ev.Frame) }})
		}
	}
	s.rows = func(string) []sheetRow { return rows }
	d.e.showSheet(s)
}

func (d *clipDesk) editCue(i int) {
	c := d.clip.Cues[i]
	s := &sheet{name: "clip-cue", title: c.Name, note: fmt.Sprintf("Frame %d", c.Frame), back: d.cueList}
	edit := func(update func(*entity.Cue)) error {
		return d.change(false, func() { update(&d.clip.Cues[i]) })
	}
	done := func(err error) {
		if err != nil {
			s.problem = sentence(err)
			return
		}
		d.e.showSheet(d.s)
		d.preview()
	}
	args := ""
	if len(c.Args) > 0 {
		data, _ := json.Marshal(c.Args)
		args = string(data)
	}
	s.rows = func(string) []sheetRow {
		return []sheetRow{
			{label: "Go to cue", do: func() { d.seek(c.Frame); done(nil) }},
			{label: "Rename cue", note: c.Name, do: func() {
				d.ask("Cue name", c.Name, "Name received by Go game rules", func(name string) error { return edit(func(q *entity.Cue) { q.Name = name }) })
			}},
			{label: "Move cue", note: strconv.Itoa(c.Frame), do: func() {
				d.ask("Frame", strconv.Itoa(c.Frame), "Frame number", func(text string) error {
					frame, err := strconv.Atoi(text)
					if err != nil {
						return err
					}
					return edit(func(q *entity.Cue) { q.Frame = frame })
				})
			}},
			{label: "Arguments", note: args, do: func() {
				d.ask("Arguments", args, "Enter JSON or leave empty for no arguments", func(text string) error {
					return edit(func(q *entity.Cue) { q.Args = json.RawMessage(text) })
				})
			}},
			{label: "Also on return", mark: c.OnReturn, note: "Ping-pong playback", do: func() {
				done(edit(func(q *entity.Cue) { q.OnReturn = !q.OnReturn }))
			}},
			{label: "Delete cue", do: func() {
				done(d.change(false, func() { d.clip.Cues = slices.Delete(d.clip.Cues, i, i+1) }))
			}},
		}
	}
	d.e.showSheet(s)
}
