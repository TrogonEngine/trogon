package studio

import (
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/trogonengine/trogon/environment/worlds/terrain"
)

func biomeMaskLabel(l terrain.Layer) string {
	if l.Mask == "" {
		return "All biomes"
	}
	if l.Exclude {
		return "Except " + l.Mask
	}
	return "Only " + l.Mask
}

func (d *landscapePanel) rows(string) []sheetRow {
	var rows []sheetRow
	add := func(label, note string, do func()) {
		rows = append(rows, sheetRow{label: label, note: note, do: do})
	}
	l := d.layer()
	if l.Mode == "" {
		d.s.title = "Terrain layers"
		d.s.note = "Add a stroke or select a layer to edit."
		for _, tool := range []struct {
			label string
			layer terrain.Layer
		}{
			{"Draw road", terrain.Layer{Mode: "road", Radius: 3}},
			{"Draw river", terrain.Layer{Mode: "river", Radius: 4}},
			{"Raise or lower", terrain.Layer{Mode: "sculpt", Radius: 5}},
			{"Paint biome", terrain.Layer{Mode: "paint", Radius: 5, Biome: "grass"}},
			{"Plant or clear", terrain.Layer{Mode: "plant", Radius: 6, Asset: "tree", Spacing: 3}},
		} {
			add(tool.label, "", func() { d.selectLayer(-1, tool.layer) })
		}
		add("Terrain streaming", d.profile.summary(), d.editProfile)
		if d.e.userDir != "" {
			add("Terrain profiles", "Personal", d.profiles)
			add("Brush presets", "Personal", d.chooseBrush)
		}
		d.addShareRow(add)
		if len(d.layers) > 0 {
			rows = append(rows, sheetRow{heading: true, label: "Layers in application order"})
		}
		for i, layer := range d.layers {
			note := fmt.Sprintf("%d pts · %d m", len(layer.Points), layer.Radius)
			if layer.Mask != "" {
				note += " · " + biomeMaskLabel(layer)
			}
			if layer.Density != 0 {
				note += fmt.Sprintf(" · %d%%", layer.Density)
			}
			if layer.Disabled {
				note = "Disabled"
			}
			add(fmt.Sprintf("%d. %s", i+1, layer.Mode), note, func() { d.selectLayer(i, terrain.Layer{}) })
		}
	} else {
		d.s.title = "Terrain · " + l.Mode
		d.s.note = "Click terrain to add points. X and Z use metres."
		if l.Disabled {
			d.s.note = "Enable this layer to draw more points."
		}
		add("Back to layers", "Keep preview", func() { d.selectLayer(-1, terrain.Layer{}) })
		add("Control points", fmt.Sprintf("%d", len(l.Points)), func() {
			note := map[string]string{
				"road":   "Use absolute grades in cm. Example  -12 0 80, 0 3 120, 12 0 80",
				"river":  "Use negative bed heights in cm. Example  -12 0 -180, 12 0 -220",
				"sculpt": "Use signed height changes in cm. Example  0 0 -80, 12 2 50",
				"paint":  "Use zero for height. Example  -10 0 0, 10 0 0",
				"plant":  "Use zero for height. Example  -10 0 0, 10 0 0",
			}[l.Mode]
			d.ask("X Z height, X Z height", note, pointText(l.Points), func(text string) error {
				points, err := parsePoints(text)
				if err != nil {
					return err
				}
				l.Points = points
				return d.replace(l)
			})
		})
		integer := func(label, unit string, current int32, limit int, set func(int32)) {
			add(label, fmt.Sprint(current)+unit, func() {
				d.ask(label, fmt.Sprintf("Whole numbers from 1 to %d%s", limit, unit), fmt.Sprint(current), func(text string) error {
					n, err := strconv.ParseInt(text, 10, 32)
					if err != nil || n < 1 || int(n) > limit {
						return errors.New("enter a whole number in the indicated range")
					}
					set(int32(n))
					return d.replace(l)
				})
			})
		}
		integer("Brush radius", " m", l.Radius, 128, func(n int32) { l.Radius = n })
		add("Biome mask", biomeMaskLabel(l), func() {
			names := []string{"", "grass", "forest", "rock", "water", "path"}
			l.Mask = names[(slices.Index(names, l.Mask)+1)%len(names)]
			if l.Mask == "" {
				l.Exclude = false
			}
			d.report(d.replace(l))
		})
		if l.Mask != "" {
			toggle := "Exclude this biome"
			if l.Exclude {
				toggle = "Use only this biome"
			}
			add(toggle, l.Mask, func() { l.Exclude = !l.Exclude; d.report(d.replace(l)) })
		}
		if l.Mode == "road" || l.Mode == "river" || l.Mode == "sculpt" {
			label, note := "Road height", "Absolute height in cm for new points. Leave blank to follow the ground."
			switch l.Mode {
			case "river":
				label, note = "Bed height", "Negative height in cm for new points."
			case "sculpt":
				label, note = "Height change", "Signed cm for new points. A negative value lowers the ground."
			}
			value, text := "Follow ground", ""
			if d.height != nil {
				text = fmt.Sprint(*d.height)
				value = text + " cm"
			}
			add(label, value, func() {
				d.ask(label, note, text, func(input string) error {
					if input == "" && l.Mode == "road" {
						d.height = nil
						return nil
					}
					n, err := strconv.ParseInt(input, 10, 32)
					if err != nil || n < -1000000 || n > 1000000 {
						return errors.New("enter whole centimetres from -1000000 to 1000000")
					}
					if l.Mode == "river" && n >= 0 {
						return errors.New("use a negative height for a river bed")
					}
					h := int32(n)
					d.height = &h
					return nil
				})
			})
		}
		if l.Mode == "paint" {
			add("Biome", l.Biome, func() {
				names := []string{"water", "grass", "forest", "rock", "path"}
				l.Biome = names[(slices.Index(names, l.Biome)+1)%len(names)]
				d.report(d.replace(l))
			})
		}
		if l.Mode == "plant" {
			if !l.Disabled {
				d.s.note = "Green sites have meshes. Orange sites need a prop mesh."
			}
			label := l.Asset
			if label == "" {
				label = "Clear sites"
			}
			add("Prop name", label, func() {
				d.ask("Prop name", "Use a name registered by the game's terrain plugin. Leave blank to clear sites.", l.Asset, func(text string) error { l.Asset = text; return d.replace(l) })
			})
			integer("Spacing", " m", l.Spacing, 256, func(n int32) { l.Spacing = n })
			density := l.Density
			if density == 0 {
				density = 100
			}
			integer("Site density", "%", density, 100, func(n int32) { l.Density = n })
		}
		if d.e.userDir != "" {
			add("Save brush preset", "Settings only", d.saveBrush)
		}
		if d.active >= 0 {
			if len(l.Points) > 1 {
				add("Remove last point", "", func() { l.Points = l.Points[:len(l.Points)-1]; d.report(d.replace(l)) })
			}
			toggle := "Disable layer"
			if l.Disabled {
				toggle = "Enable layer"
			}
			add(toggle, "", func() { l.Disabled = !l.Disabled; d.report(d.replace(l)) })
			move := func(i int) {
				next := slices.Clone(d.layers)
				next[d.active], next[i] = next[i], next[d.active]
				if d.report(d.change(next)) {
					d.active = i
				}
			}
			if d.active > 0 {
				add("Move earlier", "", func() { move(d.active - 1) })
			}
			if d.active+1 < len(d.layers) {
				add("Move later", "", func() { move(d.active + 1) })
			}
			add("Remove layer", "", func() {
				if d.report(d.change(slices.Delete(slices.Clone(d.layers), d.active, d.active+1))) {
					d.selectLayer(-1, terrain.Layer{})
				}
			})
		}
	}
	if len(d.undo) > 0 {
		add("Undo terrain edit", "Ctrl+Z", func() { d.history(false) })
	}
	if len(d.redo) > 0 {
		add("Redo terrain edit", "Ctrl+Y", func() { d.history(true) })
	}
	return rows
}
