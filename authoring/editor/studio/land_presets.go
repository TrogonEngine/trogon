package studio

import (
	"encoding/json/v2"
	"errors"
	"path/filepath"
	"strings"

	"github.com/trogonengine/trogon/environment/worlds/terrain"
)

// A preset starts a new stroke. Keep the tool's next height, including
// the distinction between following the ground and a road at zero.
type terrainBrushPreset struct {
	Brush  terrain.Layer `json:"brush"`
	Height *int32        `json:"height_cm,omitempty"`
}

func (b terrainBrushPreset) validate() error {
	l := b.Brush
	if l.Disabled || len(l.Points) != 0 {
		return errors.New("a brush cannot contain a disabled layer or control points")
	}
	switch l.Mode {
	case "river", "sculpt":
		if b.Height == nil {
			return errors.New("missing brush height")
		}
	case "road":
	default:
		if b.Height != nil {
			return errors.New("painting and planting do not use a height")
		}
	}
	// Validate all settings using the same rules as a real stroke.
	l.Points = []terrain.ControlPoint{{}}
	if b.Height != nil {
		l.Points[0].HeightCM = *b.Height
	}
	_, err := terrain.CompileLandscape([]terrain.Layer{l})
	return err
}

func (e *studio) brushFolder() string {
	return filepath.Join(e.presetFolder(), "terrain")
}

func (d *landscapePanel) saveBrush() {
	l := d.layer()
	l.Points, l.Disabled = nil, false
	b := terrainBrushPreset{Brush: l, Height: d.height}
	q := &sheet{name: "save-terrain-brush", title: "Save brush preset", ask: "Preset name", note: "Save the brush settings for all your projects. Control points stay in this scene.", done: "Save preset", back: d.show, dismiss: d.show}
	q.enter = func(name string) error {
		if err := b.validate(); err != nil {
			return err
		}
		data, err := json.Marshal(b)
		if err != nil {
			return err
		}
		if err = d.e.writePreset(d.e.brushFolder(), strings.TrimSpace(name), append(data, '\n')); err != nil {
			return err
		}
		d.show()
		return nil
	}
	d.e.showSheet(q)
}

func (d *landscapePanel) chooseBrush() {
	dir := d.e.brushFolder()
	names, err := d.e.presetFiles(dir)
	if !d.report(err) {
		return
	}
	q := &sheet{name: "terrain-brushes", title: "Brush presets", note: "Select a preset to start a new stroke.", back: d.show, dismiss: d.show}
	if len(names) == 0 {
		q.note = "Choose a terrain brush and select Save brush preset to add it here."
	}
	rows := []sheetRow{{label: "Back to layers", key: "Esc", do: d.show}}
	for _, name := range names {
		rows = append(rows, sheetRow{label: name, raw: true, do: func() {
			data, err := d.e.readPreset(dir, name)
			var b terrainBrushPreset
			if err == nil {
				err = json.Unmarshal(data, &b, json.RejectUnknownMembers(true))
			}
			if err == nil {
				err = b.validate()
			}
			if err != nil {
				q.problem = sentence(err)
				return
			}
			d.selectLayer(-1, b.Brush)
			d.height = b.Height
			d.show()
		}})
	}
	q.rows = func(string) []sheetRow { return rows }
	d.e.showSheet(q)
}
