package studio

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"

	"github.com/trogonengine/trogon/authoring/editor/design/sculpt"
	"github.com/trogonengine/trogon/foundation/core"
)

// Keep source documents and intermediate renders out of game packages.
// Import the finished assets through the same path as dropped files.
func (e *studio) authorDir() (string, error) {
	d := filepath.Join(e.root, ".author")
	if err := os.Mkdir(d, 0755); err != nil && !os.IsExist(err) {
		return "", err
	}
	st, err := os.Lstat(d)
	if err != nil {
		return "", err
	}
	if !st.IsDir() {
		return "", errors.New(".author must be a project directory")
	}
	return d, nil
}

func readArt(dir, name string, dst any) error {
	f, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	b, err := f.ReadFile(name)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(b, dst)
}

func saveArt(dir, name string, value any) error {
	b, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return core.WriteFileAtomic(filepath.Join(dir, name), b)
}

func (e *studio) importArt(paths ...string) {
	e.closeSheet()
	e.status = "Saved in .author"
	e.openAssetPanel()
	if e.assetPanel != nil {
		e.importFiles(paths, nil)
	}
}

func (s *sheet) preview(img *image.RGBA, brush func(x, y int, first bool)) {
	s.chart = 200
	s.paintChart = func(p painter, r image.Rectangle) {
		w := min(r.Dx(), r.Dy()*img.Rect.Dx()/img.Rect.Dy())
		h := min(r.Dy(), w*img.Rect.Dy()/img.Rect.Dx())
		x, y := r.Min.X+(r.Dx()-w)/2, r.Min.Y+(r.Dy()-h)/2
		s.canvas = image.Rect(x, y, x+w, y+h)
		p.picture(s.canvas, scaleImage(img, p.px(s.canvas).Size()))
	}
	if brush != nil {
		s.stroke = func(pt image.Point, first bool) {
			r := s.canvas
			brush((pt.X-r.Min.X)*img.Rect.Dx()/r.Dx(), (pt.Y-r.Min.Y)*img.Rect.Dy()/r.Dy(), first)
		}
	}
}

func (e *studio) sculptTerrain() {
	dir, err := e.authorDir()
	if err != nil {
		e.fail(err)
		return
	}
	t := sculpt.Default()
	if err = readArt(dir, "terrain.json", &t); err != nil {
		e.fail(err)
		return
	}
	s := &sheet{name: "sculpt", title: "Sculpt terrain", note: "Click a surface to place a brush. The cube spans −8 to +8 m on each axis."}
	var mesh sculpt.Mesh
	var angle float32 = .45
	radius := float32(1.5)
	cut := true
	var refresh func()
	update := func(next sculpt.Terrain) bool {
		m, err := next.Remesh()
		if err != nil {
			s.problem = err.Error()
			return false
		}
		t, mesh = next, m
		s.problem = ""
		refresh()
		return true
	}
	initial := t
	var undo, redo []sculpt.Terrain
	edit := func(next sculpt.Terrain) bool {
		prev := t
		if !update(next) {
			return false
		}
		undo = append(undo, prev)
		redo = nil
		return true
	}
	restore := func(forward bool) {
		src, dst := &undo, &redo
		if forward {
			src, dst = dst, src
		}
		i := len(*src) - 1
		prev := t
		if i >= 0 && update((*src)[i]) {
			*src = (*src)[:i]
			*dst = append(*dst, prev)
		}
	}
	add := func(b sculpt.Brush) bool {
		next := t
		next.Layers = append(slices.Clip(t.Layers), b)
		return edit(next)
	}
	refresh = func() {
		view := mesh.View(560, 200, angle)
		s.preview(view.Image(nil, .6), func(x, y int, first bool) {
			h := view.Pixels[x+y*view.Width]
			if first && h.Covered {
				add(sculpt.Brush{Center: h.Position, Radius: vec{radius, radius, radius}, Cut: cut})
			}
		})
		s.title = fmt.Sprintf("Sculpt terrain   ·   %d layers   ·   %d triangles", len(t.Layers), len(mesh.Indices)/3)
	}
	if !update(t) {
		e.fail(errors.New(s.problem))
		return
	}
	save := func() {
		b, err := mesh.GLB()
		path := filepath.Join(dir, "terrain.glb")
		if err == nil {
			err = saveArt(dir, "terrain.json", t)
		}
		if err == nil {
			err = core.WriteFileAtomic(path, b)
		}
		if err != nil {
			s.problem = err.Error()
			return
		}
		e.importArt(path)
	}
	s.rows = func(string) []sheetRow {
		action := "Add"
		if cut {
			action = "Cut"
		}
		return []sheetRow{
			{label: action + "   ·   Switch brush", do: func() { cut = !cut }},
			{label: fmt.Sprintf("Radius %.1f m   ·   Change size", radius), do: func() {
				radius += .5
				if radius > 4 {
					radius = .5
				}
			}},
			{label: "Rotate view", do: func() { angle += .55; refresh() }},
			{label: "Place a " + action + " brush by coordinates", do: func() {
				back := func() { e.showSheet(s) }
				q := &sheet{name: "ellipsoid", title: action + " ellipsoid", ask: "X Y Z and three radii", note: "Try 0 -2 0 1 1 6 to tunnel through the initial block", done: action, back: back, dismiss: back}
				q.enter = func(text string) error {
					b := sculpt.Brush{Cut: cut}
					if _, err := fmt.Sscan(text, &b.Center[0], &b.Center[1], &b.Center[2], &b.Radius[0], &b.Radius[1], &b.Radius[2]); err != nil {
						return errors.New("enter six numbers")
					}
					if !add(b) {
						return errors.New(s.problem)
					}
					back()
					return nil
				}
				e.showSheet(q)
			}},
			{label: fmt.Sprintf("Remesh   ·   %d cells per axis", t.Cells), do: func() {
				next := t
				next.Cells += 16
				if next.Cells > 88 {
					next.Cells = 24
				}
				edit(next)
			}},
			{label: "Remove last layer", do: func() {
				if len(t.Layers) > 1 {
					next := t
					next.Layers = t.Layers[:len(t.Layers)-1]
					edit(next)
				}
			}},
			{label: "Undo last edit", do: func() { restore(false) }},
			{label: "Redo last edit", do: func() { restore(true) }},
			{label: "Save layers and import terrain.glb", do: save},
		}
	}
	e.artSheet(s, func() bool { return t.Cells != initial.Cells || !slices.Equal(t.Layers, initial.Layers) }, save, restore)
}

func (e *studio) paintModel() {
	if e.none() {
		return
	}
	id := e.current().mesh.Mesh
	state := e.view.meshes.get(id)
	if !state.ok {
		e.fail(errors.New("select a loaded model with UVs"))
		return
	}
	src, _ := e.view.meshes.reg.Mesh(state.h)
	if src == nil {
		return
	}
	mesh, err := sculpt.Model(src)
	if err != nil {
		e.fail(err)
		return
	}
	dir, err := e.authorDir()
	if err != nil {
		e.fail(err)
		return
	}
	name := fmt.Sprintf("paint-%s", id.String())
	var doc sculpt.Paint
	if err = readArt(dir, name+".json", &doc); err != nil {
		e.fail(err)
		return
	}
	s := &sheet{name: "paint-model", title: "Paint material mask", note: "Drag on the model to paint UV0. Gold shows the mask. Rotate to reach the back."}
	mask := image.NewGray(image.Rect(0, 0, 512, 512))

	saved := slices.Clone(doc.Edits)
	doc.Replay(mask)
	var view sculpt.Preview
	angle, radius, strength := float32(0), float32(.04), float32(1)
	modes := [...]string{"Paint", "Erase", "Move light boundary"}
	mode := 0
	var drag sculpt.Drag
	var refresh func()
	refresh = func() {
		s.preview(view.Image(mask, doc.Boundary()), func(x, y int, first bool) {
			if first {
				s.problem = ""
				drag = sculpt.Drag{}
			}
			if mode == 2 {
				doc.SetBoundary(float32(x)/float32(view.Width-1), first)
			} else if drag.Paint(&doc, mask, view, image.Pt(x, y), sculpt.Stroke{Radius: radius, Strength: strength, Erase: mode == 1}) {
				s.problem = "Use UVs in the 0–1 range"
			}
			refresh()
		})
	}
	rotate := func() { view = mesh.View(560, 200, angle); refresh() }
	rotate()
	restore := func(forward bool) {
		s.stroking = false
		if forward && doc.Redo() || !forward && doc.Undo() {
			doc.Replay(mask)
			refresh()
		}
	}
	save := func() {
		ramp := image.NewGray(image.Rect(0, 0, 256, 1))
		for x := 0; x < 256; x++ {
			if float32(x)/255 >= doc.Boundary() {
				ramp.SetGray(x, 0, color.Gray{Y: 255})
			}
		}
		if err := saveArt(dir, name+".json", doc); err != nil {
			s.problem = err.Error()
			return
		}
		var paths []string
		for i, img := range []*image.Gray{mask, ramp} {
			var buf bytes.Buffer
			if err := png.Encode(&buf, img); err != nil {
				s.problem = err.Error()
				return
			}
			path := filepath.Join(dir, name+[]string{"-mask.png", "-ramp.png"}[i])
			if err := core.WriteFileAtomic(path, buf.Bytes()); err != nil {
				s.problem = err.Error()
				return
			}
			paths = append(paths, path)
		}
		e.importArt(paths...)
	}
	s.rows = func(string) []sheetRow {
		return []sheetRow{
			{label: fmt.Sprintf("%s   ·   Switch tool   ·   Boundary %.2f", modes[mode], doc.Boundary()), do: func() { mode = (mode + 1) % len(modes) }},
			{label: fmt.Sprintf("Radius %.0f px   ·   Change size", radius*512), do: func() {
				radius *= 2
				if radius > .17 {
					radius = .01
				}
			}},
			{label: fmt.Sprintf("Strength %.0f%%   ·   Change strength", strength*100), do: func() {
				strength -= .25
				if strength <= 0 {
					strength = 1
				}
			}},
			{label: "Rotate view", do: func() { angle += .55; rotate() }},
			{label: "Undo last stroke", do: func() { restore(false) }},
			{label: "Redo stroke", do: func() { restore(true) }},
			{label: "Save strokes and import mask and light ramp", do: save},
		}
	}
	e.artSheet(s, func() bool {
		return !slices.EqualFunc(saved, doc.Edits, func(a, b sculpt.PaintEdit) bool { return a.Boundary == b.Boundary && slices.Equal(a.Dabs, b.Dabs) })
	}, save, restore)
}
