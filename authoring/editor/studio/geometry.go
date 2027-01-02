package studio

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/graphics/render/resources/geometrypages"
	"github.com/trogonengine/trogon/graphics/render/scene/scenerender"
)

func (e *studio) geometryPanel() {
	if e.shared == nil {
		f, err := project.ReadProfile(e.root, e.profileName)
		if err != nil {
			e.fail(err)
			return
		}
		e.shared = f
	}
	const hint = "No pages resident. Check Geometry streaming under Ray tracing and streaming in Project settings."
	s := &sheet{name: "geometry", title: "Geometry streaming", side: true, note: hint}
	view := &e.geometryView
	update := func() {
		if e.sceneRenderer != nil {
			e.sceneRenderer.SetGeometryView(*view)
		}
		e.redraw()
	}
	s.rows = func(string) []sheetRow {
		labels := []string{"Natural", "Page", "Level", "Detail"}
		s.note = hint
		if e.sceneRenderer != nil {
			st := e.sceneRenderer.GeometryStats()
			if st.Resident != 0 || st.Pending != 0 || st.UploadedBytes != 0 {
				s.note = fmt.Sprintf("%d resident   ·   %d pending   ·   %d KiB uploaded", st.Resident, st.Pending, st.UploadedBytes>>10)
			}
		}
		rows := []sheetRow{
			{label: "Colour by", note: labels[view.Debug.Colour], do: func() {
				view.Original = false
				view.Debug.Colour = (view.Debug.Colour + 1) % (geometrypages.ByDetail + 1)
				update()
			}},
			{label: "Freeze detail", mark: view.Debug.Freeze, do: func() { view.Original = false; view.Debug.Freeze = !view.Debug.Freeze; update() }},
			{label: "Compare original", mark: view.Original, do: func() { view.Original = !view.Original; view.Debug.Freeze = false; update() }},
			{label: "Reset view", do: func() { *view = scenerender.GeometryView{}; update() }},
			{label: "Project rules", heading: true},
		}
		if id := assets.GUID(e.current().mesh.Mesh); !id.IsZero() {
			rows = append(rows, sheetRow{label: "Selected mesh", note: e.current().name, do: func() { e.geometryRule(assets.GeometryRule{Mesh: id}) }})
		}
		rows = append(rows, sheetRow{label: "Folder rule", do: func() {
			e.showSheet(&sheet{name: "geometry-folder", title: "Asset folder", ask: "Folder under assets", note: "Use . for all asset folders", done: "Edit rule", back: e.geometryPanel, dismiss: e.geometryPanel, enter: func(text string) error {
				rule := assets.GeometryRule{Folder: strings.TrimSpace(text)}
				if err := (assets.GeometryRules{rule}).Validate(); err != nil {
					return err
				}
				e.geometryRule(rule)
				return nil
			}})
		}})
		for _, rule := range e.shared.Values.Geometry {
			note := "Default pixel error"
			if rule.Disabled {
				note = "Ordinary meshes"
			} else if rule.PixelError > 0 {
				note = fmt.Sprintf("%g px", rule.PixelError)
			}
			rows = append(rows, sheetRow{label: geometryLabel(rule), note: note, do: func() { e.geometryRule(rule) }})
		}
		return rows
	}
	e.showSheet(s)
}

func geometryLabel(r assets.GeometryRule) string {
	if r.Folder != "" {
		return "assets/" + r.Folder
	}
	return r.Mesh.String()
}

func (e *studio) geometryRule(r assets.GeometryRule) {
	rules := e.shared.Values.Geometry
	index := slices.IndexFunc(rules, func(v assets.GeometryRule) bool { return v.Folder == r.Folder && v.Mesh == r.Mesh })
	if index >= 0 {
		r = rules[index]
	}
	s := &sheet{name: "geometry-rule", title: geometryLabel(r), note: "Zero uses the renderer default. A mesh rule takes precedence over folders.", back: e.geometryPanel, dismiss: e.geometryPanel}
	save := func(remove bool) {
		next := e.shared.Values
		next.Geometry = slices.Clone(rules)
		switch {
		case remove:
			next.Geometry = slices.Delete(next.Geometry, index, index+1)
		case index >= 0:
			next.Geometry[index] = r
		default:
			next.Geometry = append(next.Geometry, r)
		}
		if err := e.shared.Save(next); err != nil {
			s.problem = sentence(err)
			return
		}
		if e.sceneRenderer != nil {
			if err := e.sceneRenderer.SetGeometryRules(next.Geometry); err != nil {
				s.problem = sentence(err)
				return
			}
		}
		e.geometryPanel()
		e.redraw()
	}
	s.rows = func(string) []sheetRow {
		rows := []sheetRow{{label: "Use ordinary meshes", mark: r.Disabled, do: func() { r.Disabled = !r.Disabled }}}
		number := func(label, note string, v *int) {
			value := fmt.Sprint(r.PixelError)
			if v != nil {
				value = fmt.Sprint(*v)
			}
			rows = append(rows, sheetRow{label: label, note: value, do: func() {
				back := func() { e.showSheet(s) }
				e.showSheet(&sheet{name: "geometry-value", title: label, note: note, ask: label, text: value, done: "Apply", back: back, dismiss: back, enter: func(text string) error {
					old := r
					if v == nil {
						x, err := strconv.ParseFloat(strings.TrimSpace(text), 32)
						if err != nil {
							return errors.New("enter a pixel error")
						}
						r.PixelError = float32(x)
					} else {
						x, err := strconv.Atoi(strings.TrimSpace(text))
						if err != nil {
							return errors.New("enter a whole number")
						}
						*v = x
					}
					if err := (assets.GeometryRules{r}).Validate(); err != nil {
						r = old
						return err
					}
					back()
					return nil
				}})
			}})
		}
		if !r.Disabled {
			number("Minimum triangles", "Default 2048", &r.MinTriangles)
			number("Page size in KiB", "Default 64. Maximum 1024.", &r.PageKiB)
			number("Pixel error", "Default 1.5. Lower for finer detail.", nil)
			number("Detail slots", "Additional slots beyond the coarse pages. Zero allows all.", &r.DetailSlots)
		}
		rows = append(rows, sheetRow{label: "Save rule", do: func() { save(false) }})
		if index >= 0 {
			rows = append(rows, sheetRow{label: "Remove rule", do: func() { save(true) }})
		}
		return rows
	}
	e.showSheet(s)
}
