package studio

import (
	"errors"
	"fmt"

	"github.com/trogonengine/trogon/authoring/editor/panels/character"
)

func (e *studio) reviewClip() {
	p := e.char.pose
	if p == nil && e.char.ed != nil && e.play == nil {
		lines := e.char.ed.Preset().Lines
		i := e.char.line
		if i >= 0 && i < len(lines) && lines[i].Clip != nil && len(lines[i].Clip.Channels) > 0 {
			ch := lines[i].Clip.Channels[0]
			t := timelineTrack{kind: translationTrack, name: ch.Joint}
			switch ch.Path {
			case "rotation":
				t.kind = rotationTrack
			case "scale":
				t.kind = scaleTrack
			}
			if err := e.loadPose(lines[i].ID, t, 0); err != nil {
				e.fail(err)
				return
			}
			p = e.char.pose
		}
	}
	if p == nil || p.track < 0 || p.track >= len(p.tracks) || !p.tracks[p.track].motionChannel() {
		e.fail(errors.New("choose an imported track in Body keys"))
		return
	}
	tr, line := p.tracks[p.track], p.sample.Line()
	if line.Clip == nil {
		e.fail(errors.New("import a motion clip first"))
		return
	}
	for _, ch := range line.Clip.Channels {
		if ch.Joint != tr.name || ch.Path != string(tr.kind) {
			continue
		}
		limit, action := character.LoopCheck{Position: .001, Velocity: .01}, "Save loop check"
		if ch.Check != nil {
			limit, action = *ch.Check, "Remove loop check"
		}
		r, err := ch.AnalyzeLoop(limit)
		if err != nil {
			e.fail(err)
			return
		}
		s := &sheet{name: "review-clip", title: "Review " + tr.name + " " + ch.Path, note: fmt.Sprintf("Loop %s · gap %.4g · speed gap %.4g/s", map[bool]string{true: "passes", false: "fails"}[r.Passed], r.Gap, r.VelocityGap)}
		sample, problem := e.char.ed.SampleReview(line.ID, tr.name, ch.Check)
		s.rows = func(string) []sheetRow {
			var rows []sheetRow
			if problem == nil {
				cue := "Save the check to pin current speech cues"
				if ch.Check != nil {
					cue = fmt.Sprintf("Speech cues %s   ·   max drift %s", map[bool]string{false: "pass", true: "changed"}[sample.CueMismatch], sample.CueDrift)
				}
				rows = append(rows, sheetRow{label: fmt.Sprintf("Lowest joint Y   %.4g m at %s", sample.MinimumY, sample.At), raw: true}, sheetRow{label: cue, raw: true})
			} else {
				rows = append(rows, sheetRow{label: problem.Error(), raw: true})
			}
			for _, op := range []string{action, "Anticipation", "Overshoot"} {
				rows = append(rows, sheetRow{label: op, do: func() {
					if err := e.char.ed.ReviewEdit(line.ID, tr.name, ch.Path, op); err != nil {
						s.problem = err.Error()
						return
					}
					e.closeSheet()
					if err := e.loadPose(line.ID, tr, p.sample.Cursor()); err != nil {
						e.fail(err)
					}
				}})
			}
			return rows
		}
		e.showSheet(s)
		return
	}
	e.fail(errors.New("the selected track has no imported channel"))
}
