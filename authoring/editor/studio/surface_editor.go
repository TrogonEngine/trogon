package studio

import (
	"fmt"
	"image"
	"math"
	"path"
	"slices"
	"strings"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/panels/material"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"github.com/trogonengine/trogon/graphics/render/scene/surfaces"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

type surfaceEditor struct {
	doc                             *material.Document
	textures                        []string
	binding                         assets.TextureSlot
	choice                          int
	model                           *gfx.MeshData
	frame                           mgl32.Mat4
	useModel                        bool
	report                          string
	selected, slot, function, first int
	angle                           float32
	weather                         int
	revision                        uint64
	message                         string
}
type surfaceGPU struct {
	showingModel bool
	owner        *render.Renderer
	editor       *surfaceEditor
	revision     uint64
	mesh         gfx.MeshID
	mat          gfx.MaterialID
	maps         map[assets.GUID]gfx.TextureID
}

func (g *surfaceGPU) release() {
	if g.owner != nil {
		if g.mat != 0 {
			_ = g.owner.DestroyMaterial(g.mat)
		}
		for _, id := range g.maps {
			_ = g.owner.DestroyTexture(id)
		}
		if g.mesh != 0 {
			_ = g.owner.DestroyMesh(g.mesh)
		}
	}
	*g = surfaceGPU{}
}

func (g *surfaceGPU) draw(r *render.Renderer, u *surfaceEditor, p *gfx.FramePacket, panel image.Rectangle) bool {
	if len(p.Views)+len(p.Instances) != 0 {
		return false
	}
	var err error
	if g.mesh != 0 && (g.showingModel != u.useModel || g.editor != nil && g.editor != u) {
		g.release()
	}
	if g.mesh == 0 {
		g.owner = r
		g.showingModel = u.useModel
		sphere := shapes.SphereMesh(48, 72)
		sphere.Format = gfx.MeshPosNormalUVTangent
		vertices := sphere.Vertices
		sphere.Vertices = nil
		for i := 0; i < len(vertices); i += 6 {
			j := i / 6
			u, v := float32(j%73)/72, float32(j/73)/48
			sin, cos := math.Sincos(float64(u) * 2 * math.Pi)
			sphere.Vertices = append(sphere.Vertices, vertices[i:i+6]...)
			sphere.Vertices = append(sphere.Vertices, u, v, -float32(sin), 0, float32(cos), -1)
		}
		if u.useModel {
			sphere = u.model
		}
		g.mesh, err = r.CreateMesh(sphere)
		if err != nil {
			u.message = err.Error()
			return false
		}
	}
	if g.editor != u || g.revision != u.revision {
		m := u.doc.Values()
		maps := g.maps
		deps := m.Dependencies()
		reload := g.editor != u || len(maps) != len(deps)
		for _, id := range deps {
			if maps[id] == 0 {
				reload = true
			}
		}
		if reload {
			textures, err := u.doc.PreviewTextures()
			if err != nil {
				u.message = err.Error()
				return false
			}
			maps = map[assets.GUID]gfx.TextureID{}
			for guid, data := range textures {
				id, err := r.UploadTexture(&data)
				if err != nil {
					for _, id := range maps {
						_ = r.DestroyTexture(id)
					}
					u.message = err.Error()
					return false
				}
				maps[guid] = id
			}
		}
		d := m.MaterialDesc(func(id assets.GUID) gfx.TextureID { return maps[id] })
		next, err := r.CreateMaterial(&d)
		if err != nil {
			if reload {
				for _, id := range maps {
					_ = r.DestroyTexture(id)
				}
			}
			u.message = err.Error()
			return false
		}
		if g.mat != 0 {
			_ = r.DestroyMaterial(g.mat)
		}
		if reload {
			for _, id := range g.maps {
				_ = r.DestroyTexture(id)
			}
			g.maps = maps
		}
		g.editor, g.revision, g.mat = u, u.revision, next
	}
	aspect := float32(panel.Dx()) / float32(panel.Dy())
	p.Views = append(p.Views, gfx.View{Target: gfx.TargetPanel, X: uint32(panel.Min.X), Y: uint32(panel.Min.Y), Width: uint32(panel.Dx()), Height: uint32(panel.Dy()), View: mgl32.Translate3D(0, 0, -3.1/min(1, aspect)), Proj: gfx.PerspectiveReverseZ(.89, aspect, .1)})
	transform, parts := mgl32.Ident4(), 1
	if u.useModel {
		transform, parts = u.frame, max(1, len(u.model.Submeshes))
	}
	for i := range parts {
		p.Instances = append(p.Instances, gfx.Instance{Mesh: g.mesh, Submesh: uint32(i), Material: g.mat, Transform: transform, Color: mgl32.Vec4{1, 1, 1, 1}})
	}
	p.Sun = gfx.DirectionalLight{Direction: mgl32.HomogRotate3DY(u.angle).Mul4x1(mgl32.Vec4{-.5, -.5, -1, 0}).Vec3().Normalize(), Color: vec{1, .95, .87}}
	p.Environment = gfx.Environment{Exposure: 1, NoBloom: true, NoContactShadows: true, NoAO: true, Sky: weather.Sky{Zenith: vec{.45, .53, .65}, Horizon: vec{.25, .27, .3}, Ground: vec{.035, .03, .025}}}
	switch u.weather {
	case 1:
		p.Environment.Climate = weather.Climate{Wetness: 1, Puddles: .79, Rain: 1, Seconds: float32(p.Tick%245760) / 60}
	case 2:
		p.Environment.Climate = weather.Climate{Snow: 1}
	}
	return true
}

func (e *studio) openSurface(id uuid.UUID) {
	doc, err := material.Open(e.root, assets.GUID(id))
	if err != nil {
		e.status = err.Error()
		return
	}
	if doc.Values().Shader != assets.ShaderPBR {
		e.status = "Select a PBR .material source"
		return
	}
	u := &surfaceEditor{doc: doc, revision: 1}
	u.textures, err = doc.Textures()
	if err != nil {
		u.message = err.Error()
	}
	if n := e.current(); n.mesh.Material == id {
		m := &e.view.meshes
		if state := m.get(n.mesh.Mesh); state.ok && state.half.Len() > 0 {
			if source, ok := m.reg.Mesh(state.h); ok {
				model, err := source.MeshData()
				if err == nil {
					// Preview the selected mesh in bind pose outside the live scene.
					model.Skin = nil
					model.Morphs = nil
					u.model, u.useModel = &model, true
					k := 1.1 / state.half.Len()
					c := state.center
					u.frame = mgl32.Scale3D(k, k, k).Mul4(mgl32.Translate3D(-c[0], -c[1], -c[2]))
					u.report = "Selected mesh · No UVs"
					if report, err := surfaces.Inspect(&model, false, 1024, 1024); err == nil {
						u.report = fmt.Sprintf("Selected mesh · %.0f texels/m at 1K · %d collapsed UVs · %d invalid normals", report.TexelsPerMetre, report.CollapsedUV, report.InvalidNormals)
					}
				}
			}
		}
	}
	e.surfaceEditor = u
	e.buttons = nil
	e.painted = image.Point{}
}
func (e *studio) closeSurface(discard bool) {
	u := e.surfaceEditor
	if !discard && u.doc.Dirty() {
		u.message = "Save or discard the material edits before closing."
		return
	}
	if err := u.doc.Close(discard); err != nil {
		u.message = err.Error()
		return
	}
	e.surfaceEditor = nil
	e.buttons = nil
	e.painted = image.Point{}
}

// typed is result for a typed number, whose field shows the error.
func (u *surfaceEditor) typed(err error) error {
	if err == nil {
		u.result(nil)
	}
	return err
}
func (u *surfaceEditor) result(err error) {
	u.message = ""
	if err != nil {
		u.message = err.Error()
		return
	}
	u.revision++
}

var surfaceSlots = []string{"red", "green", "blue", "roughness", "metallic", "clearcoat", "wetness", "weather_exposure", "anisotropy", "sheen", "opacity", "ior", "thickness", "absorption.red", "absorption.green", "absorption.blue", "subsurface.red", "subsurface.green", "subsurface.blue", "glow.red", "glow.green", "glow.blue", "scatter.red", "scatter.green", "scatter.blue"}
var surfaceFunctions = []string{"parameter", "invert", "multiply", "mix", "add", "min", "max", "smoothstep", "square", "u", "v", "height", "roughness_map", "metallic_map", "ao", "base_r", "base_g", "base_b", "world_x", "world_y", "world_z", "slope", "facing", "noise", "height_mix", "fract", "sin", "abs", "subtract", "vertex_r", "vertex_g", "vertex_b", "normal_x", "normal_y", "mask_g", "mask_b", "mask_a"}

func surfaceSlotValue(m assets.Material, slot string) (float32, string) {
	value := float32(1)
	if slot != "weather_exposure" {
		value = *bake.MaterialChannels(&m)[slot]
	}
	if s := m.Surface; s != nil {
		if id := s.Outputs[slot]; id > 0 && id <= len(s.Nodes) {
			n := s.Nodes[id-1]
			if n.Op != "parameter" {
				return value, "Per pixel"
			}
			value = n.Value
		}
	}
	return value, fmt.Sprintf("%.4g", value)
}

// Present each node with its upstream sockets and expose its output as
// a source for any number of surface channels or subsequent functions.
func (e *studio) paintSurface(p painter) {
	u := e.surfaceEditor
	g := u.doc.Graph()
	m := u.doc.Values()
	slot := surfaceSlots[u.slot]
	value, display := surfaceSlotValue(m, slot)
	label := slot
	if slot == "weather_exposure" {
		label = "Weather exposure"
	}
	view := e.viewRect(p.size)
	left, right := image.Rect(0, view.Min.Y, view.Min.X, view.Max.Y), image.Rect(view.Max.X, view.Min.Y, p.size.X, view.Max.Y)
	top := image.Rect(0, 0, p.size.X, view.Min.Y)
	p.fill(top, theme.Edge)
	p.text(image.Rect(pad, 0, p.size.X-450, top.Max.Y), "Material graph   /   "+u.doc.Path(), theme.Body, theme.Bright, true)
	act := func(r image.Rectangle, key, name string, off, primary bool, fn func()) {
		p.button(r, action{label: name, off: off, primary: primary}, button{field: "surface/" + key, do: fn})
	}
	for i, a := range []struct {
		key, label string
		off        bool
		fn         func()
	}{
		{"undo", "Undo", false, func() { u.result(u.doc.Undo()) }},
		{"redo", "Redo", false, func() { u.result(u.doc.Redo()) }},
		{"discard", "Discard", !u.doc.Dirty(), func() { e.closeSurface(true) }},
		{"save", "Save", !u.doc.Dirty(), func() { u.result(u.doc.Save()) }},
		{"close", "Close", false, func() { e.closeSurface(false) }},
	} {
		x := p.size.X - 450 + i*88
		act(image.Rect(x, 6, x+84, 6+ctlH), a.key, a.label, a.off, a.key == "save", a.fn)
	}
	footer := image.Rect(0, view.Max.Y, p.size.X, p.size.Y)
	p.fill(footer, theme.Edge)
	note := "Live PBR preview · Source textures up to 1024 px"
	if u.useModel {
		note = u.report
	}
	if u.message != "" {
		note = u.message
	}
	p.text(footer.Inset(4), note, theme.Small, theme.Bright, false)
	// Buttons occupy only the docks. The scene is drawn by the engine in between.
	row := func(d image.Rectangle, y int) image.Rectangle { return image.Rect(d.Min.X+pad, y, d.Max.X-pad, y+ctlH) }
	halves := func(r image.Rectangle) (image.Rectangle, image.Rectangle) {
		a, b := r, r
		a.Max.X = r.Min.X + r.Dx()/2 - 2
		b.Min.X = a.Max.X + 4
		return a, b
	}
	next := ctlH + 5
	y := p.panel(left, "Nodes", fmt.Sprint(len(g.Nodes))) + pad
	fn := surfaceFunctions[u.function]
	a, b := halves(row(left, y))
	act(a, "function", fn+" ›", false, false, func() { u.function = (u.function + 1) % len(surfaceFunctions) })
	act(b, "add", "Add", len(g.Nodes) == 128 || len(g.Nodes) == 0 && bake.MaterialArity(fn) > 0, true, func() {
		n := bake.MaterialNode{Name: fmt.Sprintf("%s %d", fn, len(g.Nodes)+1), Function: fn, Value: value}
		for i := len(g.Nodes) + 2; slices.ContainsFunc(g.Nodes, func(other bake.MaterialNode) bool { return other.Name == n.Name }); i++ {
			n.Name = fmt.Sprintf("%s %d", fn, i)
		}
		for range bake.MaterialArity(fn) {
			n.Inputs = append(n.Inputs, u.selected+1)
		}
		g.Nodes = append(g.Nodes, n)
		u.result(u.doc.SetGraph(g))
		u.selected = len(g.Nodes) - 1
	})
	y += next
	if u.model != nil {
		act(row(left, y), "model", map[bool]string{true: "Preview sphere", false: "Preview selection"}[u.useModel], false, false, func() { u.useModel = !u.useModel; u.revision++ })
		y += next
	}
	if len(u.textures) > 0 {
		a, b = halves(row(left, y))
		act(a, "binding", u.binding.String(), false, false, func() { u.binding = (u.binding + 1) % assets.NumTextureSlots })
		act(b, "assign", "Assign", false, false, func() { u.result(u.doc.SetTexture(u.binding, u.textures[u.choice])) })
		y += next
		act(row(left, y), "texture", path.Base(u.textures[u.choice])+" ›", false, false, func() { u.choice = (u.choice + 1) % len(u.textures) })
		y += next
	}
	left = u.paintFilm(p, left)
	u.selected = min(max(0, len(g.Nodes)-1), u.selected)
	count := max(1, (left.Max.Y-y-pad-next)/next)
	u.first = min(max(0, len(g.Nodes)-count), max(0, u.first))
	if u.selected < u.first || u.selected >= u.first+count {
		u.first = max(0, u.selected-count+1)
	}
	for i := u.first; i < min(len(g.Nodes), u.first+count); i++ {
		n := g.Nodes[i]
		label := fmt.Sprintf("%d  %s", i+1, n.Name)
		if len(n.Inputs) > 0 {
			label += fmt.Sprint(" ← ", n.Inputs)
		}
		act(row(left, y), fmt.Sprintf("node/%d", i+1), label, false, i == u.selected, func() { u.selected = i })
		y += next
	}
	if len(g.Nodes) > count {
		a, b = halves(row(left, left.Max.Y-next-pad))
		act(a, "previous", "Previous", u.first == 0, false, func() { u.selected = max(0, u.first-count); u.first = u.selected })
		act(b, "next", "Next", u.first+count >= len(g.Nodes), false, func() { u.first += count; u.selected = u.first })
	}
	instance := "Master"
	if g.Active > 0 {
		instance = g.Instances[g.Active-1].Name
	}
	y = p.panel(right, "Surface", instance) + pad
	act(row(right, y), "slot", fmt.Sprintf("%s   %s  ›", label, display), false, false, func() { u.slot = (u.slot + 1) % len(surfaceSlots) })
	y += next
	a, b = halves(row(right, y))
	act(a, "connect", "Connect", len(g.Nodes) == 0, true, func() { g.Outputs[slot] = u.selected + 1; u.result(u.doc.SetGraph(g)) })
	act(b, "disconnect", fmt.Sprintf("Unlink %d", g.Outputs[slot]), g.Outputs[slot] == 0, false, func() { delete(g.Outputs, slot); u.result(u.doc.SetGraph(g)) })
	y += next
	if len(g.Nodes) > 0 {
		n := &g.Nodes[u.selected]
		y = p.section(right, y, n.Name, fmt.Sprint(u.selected+1))
		if n.Function == "parameter" {
			v := n.Value
			var overrides map[string]float32
			if g.Active > 0 {
				overrides = g.Instances[g.Active-1].Overrides
				if x, ok := overrides[n.Name]; ok {
					v = x
				}
			}
			set := func(x float32) error {
				if overrides != nil {
					overrides[n.Name] = x
				} else {
					n.Value = x
				}
				return u.doc.SetGraph(g)
			}
			p.numberField(row(right, y), fmt.Sprintf("Value   %.5g", v), number{field: "surface/value", name: "Value", label: "Value", now: float64(v), lo: -endless, hi: endless,
				set: func(x float64) error { return u.typed(set(float32(x))) }})
			y += next
			step := float32(.05)
			if strings.HasPrefix(slot, "subsurface.") {
				step = .0001
			}
			if slot == "thickness" {
				step = .01
			}
			a, b = halves(row(right, y))
			for i, r := range []image.Rectangle{a, b} {
				delta := step * float32(2*i-1)
				act(r, fmt.Sprint("adjust/", i), fmt.Sprintf("%+.4g", delta), false, false, func() {
					u.result(set(float32(math.Round(float64(v+delta)*1e6) / 1e6)))
				})
			}
			y += next
			if overrides != nil {
				_, ok := overrides[n.Name]
				act(row(right, y), "inherit", "Inherit master", !ok, false, func() { delete(overrides, n.Name); u.result(u.doc.SetGraph(g)) })
				y += next
			}
		} else {
			for i, src := range n.Inputs {
				act(row(right, y), fmt.Sprint("input/", i), fmt.Sprintf("Input %d   ←   %d   ›", i+1, src), false, false, func() {
					// Skip the node itself and any downstream connection.
					for offset := 1; offset < len(g.Nodes); offset++ {
						n.Inputs[i] = (src-1+offset)%len(g.Nodes) + 1
						if err := u.doc.SetGraph(g); err == nil {
							u.result(nil)
							return
						}
					}
					u.message = "Add another compatible input first."
				})
				y += next
			}
		}
		act(row(right, y), "delete", "Remove node", false, false, func() { u.remove(g) })
		y += next
	}
	y = p.section(right, y, "Instance", "Baked selection")
	a, b = halves(row(right, y))
	act(a, "instance", "Switch", len(g.Instances) == 0, false, func() { g.Active = (g.Active + 1) % (len(g.Instances) + 1); u.result(u.doc.SetGraph(g)) })
	act(b, "new", "New", len(g.Instances) >= 64, false, func() {
		g.Active = len(g.Instances) + 1
		g.Instances = append(g.Instances, bake.MaterialInstance{Name: fmt.Sprint("Variant ", g.Active)})
		u.result(u.doc.SetGraph(g))
	})
	y += next
	a, b = halves(row(right, y))
	act(a, "rotate", "Rotate light", false, false, func() { u.angle += math.Pi / 6; u.revision++ })
	weather := [...]string{"Dry", "Rain", "Snow"}
	act(b, "weather", weather[u.weather]+"  ›", false, u.weather != 0, func() { u.weather = (u.weather + 1) % len(weather); u.revision++ })
	y += next
	style := u.doc.Surface()
	a, b = halves(row(right, y))
	act(a, "tri", "Triplanar", false, style.Triplanar, func() { style.Triplanar = !style.Triplanar; style.Parallax = 0; u.result(u.doc.SetSurface(&style)) })
	act(b, "tile", "Break tiling", false, style.Stochastic, func() { style.Stochastic = !style.Stochastic; u.result(u.doc.SetSurface(&style)) })
	y += next
	a, b = halves(row(right, y))
	act(a, "depth", "Relief", style.Triplanar, style.Parallax > 0, func() {
		if style.Parallax > 0 {
			style.Parallax = 0
		} else {
			style.Parallax = .04
		}
		u.result(u.doc.SetSurface(&style))
	})
	act(b, "detail", "Detail", false, style.Detail > 0, func() {
		if style.Detail > 0 {
			style.Detail = 0
		} else {
			style.Detail = .35
		}
		u.result(u.doc.SetSurface(&style))
	})
	y += next
	a, b = halves(row(right, y))
	act(a, "toon", "Toon", false, style.ToonSteps > 0, func() {
		if style.ToonSteps > 0 {
			style.ToonSteps = 0
			style.Outline = 0
		} else {
			style.ToonSteps = 5
			style.Outline = .24
		}
		u.result(u.doc.SetSurface(&style))
	})
	act(b, "scale", fmt.Sprintf("Scale %g×", max(style.UVScale, 1)), false, false, func() {
		style.UVScale = max(1, style.UVScale) * 2
		if style.UVScale > 16 {
			style.UVScale = 1
		}
		u.result(u.doc.SetSurface(&style))
	})
}

// paintFilm draws the thin film's rows up from the bottom of the dock and
// returns the dock left above them. The node list pages, so it can give
// way in a short window.
func (u *surfaceEditor) paintFilm(p painter, dock image.Rectangle) image.Rectangle {
	const next = ctlH + 5
	film := u.doc.Values().Optics
	on := film.Film > 0
	y := dock.Max.Y - pad - next
	if on {
		y -= 3 * next
	}
	dock.Max.Y = y
	row := func() image.Rectangle {
		y += next
		return image.Rect(dock.Min.X+pad, y-next, dock.Max.X-pad, y-next+ctlH)
	}
	p.button(row(), action{label: "Thin film", primary: on}, button{field: "surface/film", do: func() {
		if on {
			u.result(u.doc.SetFilm(0, 0, 0))
		} else {
			u.result(u.doc.SetFilm(1, 1.3, 400))
		}
	}})
	if !on {
		return dock
	}
	step := func(key, name, value string, change func(sign float32), n number) {
		n.field = "surface/" + key
		p.stepNumber(row(), "", value, theme.Soft, &[2]button{
			{name: name, field: "surface/" + key + "/0", do: func() { change(-1) }}, {name: name, field: "surface/" + key + "/1", do: func() { change(1) }}}, n)
	}
	round := func(x float32) float32 { return float32(math.Round(float64(x)*100) / 100) }
	ior := film.FilmIOR
	if ior == 0 {
		ior = 1.3
	}
	step("film-strength", "film strength", fmt.Sprintf("Strength %.0f%%", film.Film*100), func(sign float32) {
		u.result(u.doc.SetFilm(round(min(1, max(.1, film.Film+sign*.1))), ior, film.FilmThickness))
	}, number{label: "Strength", unit: "%", now: float64(film.Film * 100), lo: 10, hi: 100, set: func(v float64) error {
		return u.typed(u.doc.SetFilm(float32(v/100), ior, film.FilmThickness))
	}})
	step("film-thickness", "film thickness", fmt.Sprintf("Film %.0f nm", film.FilmThickness), func(sign float32) {
		u.result(u.doc.SetFilm(film.Film, ior, min(2000, max(0, film.FilmThickness+sign*25))))
	}, number{label: "Film", unit: "nm", now: float64(film.FilmThickness), hi: 2000, set: func(v float64) error {
		return u.typed(u.doc.SetFilm(film.Film, ior, float32(v)))
	}})
	step("film-ior", "film index of refraction", fmt.Sprintf("Index %.2f", ior), func(sign float32) {
		u.result(u.doc.SetFilm(film.Film, round(min(3, max(1, ior+sign*.05))), film.FilmThickness))
	}, number{label: "Index", now: float64(ior), lo: 1, hi: 3, set: func(v float64) error {
		return u.typed(u.doc.SetFilm(film.Film, float32(v), film.FilmThickness))
	}})
	return dock
}

func (u *surfaceEditor) remove(g bake.MaterialGraph) {
	id := u.selected + 1
	for _, n := range g.Nodes {
		if slices.Contains(n.Inputs, id) {
			u.message = "Disconnect this node from " + n.Name + " first."
			return
		}
		for i, v := range n.Inputs {
			if v > id {
				n.Inputs[i]--
			}
		}
	}
	for key, v := range g.Outputs {
		if v == id {
			delete(g.Outputs, key)
		} else if v > id {
			g.Outputs[key]--
		}
	}
	for _, item := range g.Instances {
		delete(item.Overrides, g.Nodes[id-1].Name)
	}
	g.Nodes = slices.Delete(g.Nodes, id-1, id)
	u.result(u.doc.SetGraph(g))
}
