package studio

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
)

func (p terrainProfile) summary() string {
	return fmt.Sprintf("%d m patches · %g m view · %g m physics", p.Patch, p.View, p.Physics)
}

func (d *landscapePanel) setProfile(p terrainProfile) error {
	if p == d.profile {
		return nil
	}
	return d.changeState(landscapeState{profile: p, layers: d.layers})
}

func (d *landscapePanel) editProfile() {
	text := fmt.Sprintf("%d %g %g", d.profile.Patch, d.profile.View, d.profile.Physics)
	d.ask("Patch size, view and physics distances", "Three values in metres. Patch size is a power of two from 2 to 128. View covers up to 32 patches and physics up to 8.", text, func(input string) error {
		values := strings.Fields(input)
		if len(values) != 3 {
			return errors.New("enter three distances, for example 32 256 64")
		}
		size, err := strconv.ParseInt(values[0], 10, 32)
		if err != nil {
			return errors.New("use a whole number for patch size")
		}
		view, err1 := strconv.ParseFloat(values[1], 32)
		physics, err2 := strconv.ParseFloat(values[2], 32)
		if err1 != nil || err2 != nil {
			return errors.New("enter view and physics distances in metres")
		}
		return d.setProfile(terrainProfile{int32(size), float32(view), float32(physics)})
	})
}

// A zero distance turns drawing or collision off. Require an explicit
// number for each rather than silently disabling either on missing data.
func readTerrainProfile(data []byte) (terrainProfile, error) {
	var values struct {
		Patch   int32    `json:"patch_size"`
		View    *float32 `json:"view_distance"`
		Physics *float32 `json:"physics_distance"`
	}
	if err := json.Unmarshal(data, &values, json.RejectUnknownMembers(true)); err != nil {
		return terrainProfile{}, err
	}
	if values.Patch <= 0 || values.View == nil || values.Physics == nil || *values.View < 0 || *values.Physics < 0 {
		return terrainProfile{}, errors.New("expected patch size, view distance and physics distance")
	}
	return terrainProfile{values.Patch, *values.View, *values.Physics}, nil
}

func (d *landscapePanel) profiles() {
	dir := filepath.Join(d.e.presetFolder(), "terrain-profiles")
	names, err := d.e.presetFiles(dir)
	if !d.report(err) {
		return
	}
	q := &sheet{name: "terrain-profiles", title: "Terrain profiles", note: "A profile changes patch size, view distance and physics distance in the draft.", back: d.show, dismiss: d.show}
	rows := []sheetRow{{label: "Back to layers", key: "Esc", do: d.show}, {label: "Save current profile", note: d.profile.summary(), do: func() {
		save := &sheet{name: "save-terrain-profile", title: "Save terrain profile", ask: "Profile name", note: d.profile.summary(), done: "Save profile", back: d.profiles, dismiss: d.profiles}
		save.enter = func(name string) error {
			data, err := json.Marshal(d.profile)
			if err != nil {
				return err
			}
			if err = d.e.writePreset(dir, strings.TrimSpace(name), append(data, '\n')); err != nil {
				return err
			}
			d.show()
			return nil
		}
		d.e.showSheet(save)
	}}}
	for _, name := range names {
		data, err := d.e.readPreset(dir, name)
		var p terrainProfile
		if err == nil {
			p, err = readTerrainProfile(data)
		}
		if err != nil {
			rows = append(rows, sheetRow{label: name, raw: true, note: "Invalid profile", heading: true})
			continue
		}
		rows = append(rows, sheetRow{label: name, raw: true, note: p.summary(), do: func() {
			if err := d.setProfile(p); err != nil {
				q.problem = sentence(err)
				return
			}
			d.show()
		}})
	}
	q.rows = func(string) []sheetRow { return rows }
	d.e.showSheet(q)
}
