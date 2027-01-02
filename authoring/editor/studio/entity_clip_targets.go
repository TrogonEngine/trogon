package studio

import (
	"errors"
	"fmt"

	"github.com/trogonengine/trogon/actors/animation/entity"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Slot zero is the unnamed main target. Each additional slot owns its
// own channels and cues. A single file and undo stack cover every target.
func (d *clipDesk) targetName() string {
	if d.slot == 0 {
		return ""
	}
	return d.clip.Targets[d.slot-1].Name
}

func (d *clipDesk) tracks() []entity.Track {
	if d.slot == 0 {
		return d.clip.Tracks
	}
	return d.clip.Targets[d.slot-1].Tracks
}

func (d *clipDesk) setTracks(v []entity.Track) {
	if d.slot == 0 {
		d.clip.Tracks = v
	} else {
		d.clip.Targets[d.slot-1].Tracks = v
	}
}

func (d *clipDesk) cues() []entity.Cue {
	if d.slot == 0 {
		return d.clip.Cues
	}
	return d.clip.Targets[d.slot-1].Cues
}

func (d *clipDesk) setCues(v []entity.Cue) {
	if d.slot == 0 {
		d.clip.Cues = v
	} else {
		d.clip.Targets[d.slot-1].Cues = v
	}
}

func (d *clipDesk) newTarget(name string) error {
	pos := core.Vec3Value(d.edit.roots[0].from.Position)
	return d.change(false, func() {
		tr := entity.Track{Component: "world.transform", Field: "position", Keys: []entity.Key{{Value: world.AppendJSONValue(nil, pos)}}}
		d.clip.Targets = append(d.clip.Targets, entity.Target{Name: name, Tracks: []entity.Track{tr}})
		d.slot, d.active = len(d.clip.Targets), 0
	})
}

func (d *clipDesk) switchTarget(slot int) error {
	if slot < 0 || slot > len(d.clip.Targets) {
		return errors.New("missing animation target")
	}
	previous := d.clipState
	d.slot, d.active = slot, 0
	if err := d.bind(); err != nil {
		d.clipState = previous
		return err
	}
	return nil
}

func (d *clipDesk) chooseTarget() {
	d.pause()
	back := func() { d.e.showSheet(d.s); d.preview() }
	s := &sheet{name: "animation-target", title: "Animation target", note: "Preview a set of tracks on this object. Attach the saved clip to keep the binding.", back: back}
	rows := []sheetRow{{label: "New target", note: "Start at this object's position", do: func() {
		d.ask("Target name", "", "Unique name in this clip", d.newTarget)
	}}}
	for i := range len(d.clip.Targets) + 1 {
		name, n := "Main", len(d.clip.Tracks)
		if i > 0 {
			t := d.clip.Targets[i-1]
			name, n = t.Name, len(t.Tracks)
		}
		rows = append(rows, sheetRow{label: name, note: fmt.Sprintf("%d tracks", n), mark: i == d.slot, do: func() {
			if err := d.switchTarget(i); err != nil {
				s.problem = sentence(err)
				return
			}
			back()
		}})
	}
	s.rows = func(string) []sheetRow { return rows }
	d.e.showSheet(s)
}
