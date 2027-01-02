package studio

import (
	"errors"
	"fmt"
	"image"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/panels/material"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

func (e *studio) canEditResponse() error {
	if err := e.partsFixed(); err != nil {
		return err
	}
	if e.flat || len(e.subjects()) != 1 {
		return errors.New("select one mesh in a 3D scene")
	}
	st := e.store()
	if _, ok := st.Types().ByID(gameplay.MaterialResponseComponentID); !ok {
		return errors.New("this host has no material responses")
	}
	obj, ok := st.Lookup(e.subject().id)
	if !ok || !st.Has(obj, gfx.MeshInstanceComponentID) {
		return errors.New("add a mesh first")
	}
	return nil
}

// Keep the preview out of the document. The inspector follows the saved
// component, including its normal material picker and HDR colour controls.
func (e *studio) editResponse() {
	if err := e.canEditResponse(); err != nil {
		e.fail(err)
		return
	}
	scene, id := e.scene, e.subject().id
	revision := scene.Document.Revision()
	st := e.store()
	obj, _ := st.Lookup(id)
	base := *st.Get(obj, gfx.MeshInstanceComponentID).(*gfx.MeshInstance)
	ct, _ := st.Types().ByID(gameplay.MaterialResponseComponentID)
	draft := gameplay.DefaultMaterialResponse()
	if current, ok := st.Get(obj, ct.ID()).(*gameplay.MaterialResponse); ok {
		draft = *current
	}
	s := &sheet{name: "material-response", title: "Material response", side: true, chart: 38, note: "Drag to preview. Pick a replacement material in the Inspector after saving."}
	amount := float32(1)
	preview := func() {
		for i := range e.nodes {
			if e.nodes[i].id == id {
				e.nodes[i].mesh = draft.Preview(base, amount)
				break
			}
		}
		e.redraw()
	}
	back := func() {
		e.showSheet(s)
		if e.sheet == s {
			preview()
		}
	}
	s.leavePreview = func() {
		if e.scene == scene {
			e.refresh(id)
			e.redraw()
		}
	}
	s.paintChart = func(p painter, r image.Rectangle) {
		s.scrub = r.Inset(4)
		bar := s.scrub
		for x := range bar.Dx() {
			c := draft.Preview(base, float32(x)/float32(max(1, bar.Dx()-1))).Color
			p.fill(image.Rect(bar.Min.X+x, bar.Min.Y+4, bar.Min.X+x+1, bar.Max.Y-4), shownRGB(c[0], c[1], c[2]))
		}
		x := bar.Min.X + int(float32(bar.Dx()-1)*amount)
		p.box(image.Rect(x-3, bar.Min.Y, x+4, bar.Max.Y), 2, theme.Bright, theme.Seam)
	}
	s.stroke = func(pt image.Point, _ bool) {
		amount = max(0, min(1, float32(pt.X-s.scrub.Min.X)/float32(max(1, s.scrub.Dx()-1))))
		preview()
	}
	apply := func() {
		if e.scene != scene || scene.Document.Revision() != revision || e.canEditResponse() != nil || e.subject().id != id {
			s.problem = "The scene changed. Reopen the response."
			return
		}
		c := world.SceneComponent{Name: ct.Name()}
		for _, f := range ct.Schema().Fields {
			if f.Class == core.Authored {
				value, _ := draft.GetField(f.ID)
				c.Fields = append(c.Fields, world.SceneField{ID: f.ID, Value: value})
			}
		}
		e.closeSheet()
		e.changeParts("Set material response", func(w entityEdit) error { w.put(c); return nil })
		delete(e.parts.folded, ct.ID())
		e.showPart(ct)
	}
	s.rows = func(string) []sheetRow {
		s.title = fmt.Sprintf("Material response   %d%%", int(amount*100+.5))
		inputs := []string{"Value", "Signal", "Interaction", "Graph flag"}
		rows := []sheetRow{{label: "Input", note: inputs[draft.Input], do: func() { draft.Input = (draft.Input + 1) % 4 }}}
		number := func(label, note string, id core.FieldID) {
			f := ct.Schema().Fields[id-1]
			v, _ := draft.GetField(id)
			text := string(world.AppendJSONValue(nil, v))
			rows = append(rows, sheetRow{label: label, note: text, do: func() {
				e.showSheet(&sheet{name: "response-number", title: label, note: note, ask: label, text: text, done: "Apply", back: back, dismiss: back, enter: func(raw string) error {
					v, err := world.ParseJSONValue(&f, []byte(strings.TrimSpace(raw)))
					if err != nil {
						return err
					}
					if err = f.ValidateValue(v); err != nil {
						return err
					}
					if err = draft.SetField(id, v); err != nil {
						return err
					}
					if id == 2 {
						amount = draft.Value
					}
					back()
					return nil
				}})
			}})
		}
		switch draft.Input {
		case gameplay.ResponseValue:
			number("Starting value", "From 0 to 1", 2)
			rows = append(rows, sheetRow{label: "Use preview value", do: func() { draft.Value = amount }})
		case gameplay.ResponseSignal, gameplay.ResponseInteraction:
			if draft.Input == gameplay.ResponseSignal {
				number("Signal channel", "From 1 to 32", 3)
			}
			number("Fade ticks", "At least one fixed tick", 4)
		}
		rgb := draft.Tint
		hex := hexOf(rgb[0], rgb[1], rgb[2])
		rows = append(rows, sheetRow{label: "Target tint", note: hex, swatch: true, ink: shownRGB(rgb[0], rgb[1], rgb[2]), do: func() {
			e.showSheet(&sheet{name: "response-tint", title: "Target tint", ask: "Hex colour", text: hex, done: "Apply", back: back, dismiss: back, enter: func(text string) error {
				c, ok := material.ParseHex(strings.TrimSpace(text))
				if !ok {
					return errors.New("enter six hex digits")
				}
				k := strength(rgb[0], rgb[1], rgb[2])
				for i := range 3 {
					draft.Tint[i] = c[i] * k
				}
				back()
				return nil
			}})
		}})
		if draft.Material != (uuid.UUID{}) {
			number("Switch material at", "From 0 to 1", 7)
		}
		return append(rows, sheetRow{label: "Save response", do: apply})
	}
	back()
}
