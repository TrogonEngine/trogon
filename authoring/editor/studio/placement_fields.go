package studio

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/design/placement"
)

// Editing a parameter runs a fresh preview. Only its own Apply closure
// can commit the resulting objects, after checking the tool’s Go files.
func (e *studio) placementFields(s *sheet, p *placement.Plan) []sheetRow {
	rows := []sheetRow{{label: "Tool inputs", heading: true}}
	for _, field := range p.Parameters {
		change := func(value any) error {
			inputs := placement.Inputs{}
			for _, q := range p.Parameters {
				if q.Name == field.Name {
					inputs[q.Name] = value
				} else if q.Value != q.Default {
					inputs[q.Name] = q.Value
				}
			}
			return e.previewPlacementInputs(p.Name, p, inputs)
		}
		row := sheetRow{label: field.Name, note: fmt.Sprint(field.Value)}
		if b, ok := field.Value.(bool); ok {
			row.mark = b
			row.do = func() {
				if err := change(!b); err != nil {
					s.problem = sentence(err)
				}
			}
		} else {
			row.do = func() {
				back := func() { e.showSheet(s) }
				q := &sheet{name: "placement-input", title: "Place " + p.Name, ask: field.Name, text: fmt.Sprint(field.Value), done: "Preview", back: back, dismiss: back}
				if _, number := field.Value.(float64); number {
					kind := "Number"
					if field.Integer {
						kind = "Whole number"
					}
					q.note = fmt.Sprintf("%s from %g to %g", kind, field.Min, field.Max)
					q.enter = func(text string) error {
						v, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
						if err != nil {
							return fmt.Errorf("enter a number for %s", field.Name)
						}
						return change(v)
					}
				} else {
					q.note = "Text up to 255 bytes"
					q.enter = func(text string) error { return change(text) }
				}
				e.showSheet(q)
			}
		}
		rows = append(rows, row)
	}
	rows = append(rows, sheetRow{label: "Reset inputs", do: func() {
		if err := e.previewPlacementInputs(p.Name, p, nil); err != nil {
			s.problem = sentence(err)
		}
	}}, sheetRow{label: "New objects", heading: true})
	return rows
}
