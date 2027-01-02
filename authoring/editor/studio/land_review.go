//go:build agentapi

package studio

import (
	"errors"
	"fmt"
	"image"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/panels/landreview"
	"github.com/trogonengine/trogon/environment/worlds/terrain"
)

func (d *landscapePanel) addShareRow(add func(string, string, func())) {
	add("Share terrain", "Review via MCP", func() {
		if err := d.shareTerrain(); err != nil {
			d.s.problem = sentence(err)
		}
	})
}

func (d *landscapePanel) shareTerrain() error {
	if err := d.preview(d.layers); err != nil {
		return err
	}
	e := d.e
	m, ok := e.view.terrain()
	if !ok {
		return errors.New("no terrain in the viewport")
	}
	focus := e.view.focus
	draft, err := landreview.Snapshot(d.layers, m, focus[0], focus[2])
	if err != nil {
		return err
	}
	session, err := landreview.Open(draft)
	if err != nil {
		return err
	}
	if err = e.buildJobs().Go("terrain review", session.Serve); err != nil {
		session.Close()
		return err
	}
	s := &sheet{name: "terrain-review", title: "Share terrain", note: "Sharing stops after one proposal or when you leave.", width: 740, back: d.show, dismiss: d.show}
	s.leavePreview = func() { session.Close(); e.view.focus = focus; d.revert() }
	rows := e.draftSharingRows(s, "terrain", session.Dir, "A local MCP client can read the unsaved terrain layers and nearby heights and biomes. You can review changes, removals and new layers before keeping them.")
	s.rows = func(string) []sheetRow { return rows }
	s.animate = func(time.Time) bool {
		select {
		case proposal, ok := <-session.Pending:
			s.animate = nil
			s.index, s.top, s.placed, s.stale = 0, 0, false, true
			s.title = "Review terrain"
			s.note = "Sharing stopped."
			if !ok {
				s.problem = "Sharing ended without a proposal"
				rows = []sheetRow{{label: "Return to terrain", do: d.show}}
				return true
			}
			d.reviewTerrain(s, proposal)
			return true
		default:
			return false
		}
	}
	e.showSheet(s)
	if e.sheet != s {
		session.Close()
		return errors.New("close the current dialog before sharing")
	}
	if err := d.preview(d.layers); err != nil {
		d.show()
		return err
	}
	return nil
}

func (d *landscapePanel) reviewTerrain(s *sheet, p landreview.Proposal) {
	s.side = true
	s.note = p.Name
	next := p.Layers
	showing := false
	details := []sheetRow{}
	describe := func(label string, l terrain.Layer) {
		details = append(details, sheetRow{label: label + " · " + l.Mode, heading: true})
		// Headings render only their label. Show settings in regular rows
		// so that both the viewport and the access tree expose the values.
		field := func(key, value string) {
			details = append(details, sheetRow{readOnly: true, id: fmt.Sprintf("terrain-setting-%d", len(details)), label: key, note: value})
		}
		if l.Disabled {
			field("Layer state", "Disabled")
		}
		field("Brush radius", fmt.Sprintf("%d m", l.Radius))
		if l.Mask != "" {
			field("Biome mask", biomeMaskLabel(l))
		}
		switch l.Mode {
		case "paint":
			field("Biome", l.Biome)
		case "plant":
			s.paintChart = func(p painter, _ image.Rectangle) { d.drawLayer(p, s, terrain.Layer{Mode: "plant"}) }
			if l.Asset == "" {
				field("Plant or clear", "Clear sites")
			} else {
				status := "Prop name"
				if m, ok := d.e.view.terrain(); ok && !m.HasProp(l.Asset) {
					status = "Missing mesh"
				}
				details = append(details, sheetRow{label: l.Asset, raw: true, note: status, readOnly: true})
			}
			field("Spacing", fmt.Sprintf("%d m", l.Spacing))
			density := l.Density
			if density == 0 {
				density = 100
			}
			field("Site density", fmt.Sprintf("%d%%", density))
		}
		for _, pt := range l.Points {
			details = append(details, sheetRow{label: fmt.Sprintf("X %d   Z %d", pt.X, pt.Z), note: fmt.Sprintf("%d cm", pt.HeightCM), do: func() {
				x, z := float32(pt.X), float32(pt.Z)
				if h, ok := d.e.floorHeight(x, z); ok {
					d.e.view.focus = vec{x, max(h, 0), z}
					d.e.redraw()
				}
			}})
		}
	}
	for _, change := range p.Changes {
		switch change.Action {
		case "replace":
			describe(fmt.Sprintf("Replace layer %d", change.Index), change.Before)
			describe("With", change.After)
		case "delete":
			describe(fmt.Sprintf("Delete layer %d", change.Index), change.Before)
		case "move":
			describe(fmt.Sprintf("Move layer %d to %d", change.Index, change.To), change.After)
		case "enable":
			describe(fmt.Sprintf("Enable layer %d", change.Index), change.After)
		case "disable":
			describe(fmt.Sprintf("Disable layer %d", change.Index), change.After)
		case "add":
			describe(fmt.Sprintf("Add layer %d", change.Index), change.After)
		}
	}
	s.rows = func(string) []sheetRow {
		rows := []sheetRow{{label: "Discard and return", key: "Esc", do: d.show}}
		if showing {
			rows = append(rows, sheetRow{label: "Show original", do: func() {
				if err := d.preview(d.layers); err != nil {
					s.problem = sentence(err)
					return
				}
				showing = false
				s.stale = true
			}}, sheetRow{label: "Keep in draft", do: func() {
				if err := d.change(next); err != nil {
					s.problem = sentence(err)
					return
				}
				d.show()
			}})
		} else {
			rows = append(rows, sheetRow{label: "Preview proposal", do: func() {
				if err := d.preview(next); err != nil {
					s.problem = sentence(err)
					return
				}
				showing = true
				s.stale = true
			}})
		}
		return append(rows, details...)
	}
}
