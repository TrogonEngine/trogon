package studio

import (
	"image"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// Only the launch window has a template strip. Keep its thumbnails with
// the sheet so closing it also releases the images.
type projectHome struct {
	previews map[string]*image.RGBA
}

func (e *studio) paintProjectHome(p painter) {
	s := e.sheet
	w := min(1080, p.size.X-2*36)
	x := (p.size.X - w) / 2
	right := x + w
	y := topH + min(56, max(16, (p.size.Y-540)/6))
	p.fill(image.Rect(0, topH, p.size.X, p.size.Y), theme.Coal)
	p.hline(0, p.size.X, topH, theme.Seam)

	end := e.paintSheetActions(p, right, y+4)
	p.text(image.Rect(x, y, end, y+22), s.title, theme.Title, theme.Bright, true)
	p.text(image.Rect(x, y+24, end, y+44), s.note, theme.Body, theme.Quiet, false)
	y += 64

	p.text(image.Rect(x, y, right, y+24), "Start from a template", theme.Body, theme.Soft, true)
	y += 32
	const gap = 12
	n := len(project.Templates)
	h := (w + gap) / n / 2
	for i, t := range project.Templates {
		r := image.Rect(x+i*(w+gap)/n, y, x+(i+1)*(w+gap)/n-gap, y+h+80)
		s.home.paintTemplate(p, r, t)
		p.register(r, button{name: t.Name, tip: t.About, field: "sheet/template/" + t.ID, do: func() {
			e.flow.start = t.ID
			e.askNewProject(e.projectFolder())
		}})
	}
	y += h + 104
	p.text(image.Rect(x, y, x+w/2, y+34), "Recent projects", theme.Body, theme.Soft, true)
	if s.ask != "" {
		e.paintSheetInput(p, image.Rect(right-300, y, right, y+34))
	}
	y += 46
	p.hline(x, right, y, theme.Bevel)
	y += 8
	if s.problem != "" {
		y = p.paragraph(x, right, y, s.problem, theme.Warn, 2) + 8
	}
	s.area = image.Rect(x-10, y, right+12, p.size.Y-16)
	e.paintSheetRows(p, s.area)
}

func (home *projectHome) paintTemplate(p painter, r image.Rectangle, t project.Template) {
	fill, edge := uint32(theme.Rail), uint32(theme.Bevel)
	if p.over(r) {
		fill, edge = theme.Steel, theme.Jade
	}
	p.box(r, 8, fill, edge)
	pic := r.Inset(8)
	pic.Max.Y = r.Max.Y - 80
	home.thumbnail(p, pic, t.ID)
	x, end, y := r.Min.X+12, r.Max.X-12, pic.Max.Y+8
	p.text(image.Rect(x, y, end, y+22), t.Name, theme.Body, theme.Bright, true)
	p.paragraph(x, end, y+26, t.About, theme.Quiet, 2)
}

func (home *projectHome) thumbnail(p painter, pic image.Rectangle, id string) {
	if home.previews == nil {
		home.previews = make(map[string]*image.RGBA)
	}
	img := home.previews[id]
	if size := p.px(pic).Size(); img == nil || img.Rect.Size() != size {
		img = templatePicture(p, id, size)
		home.previews[id] = img
	}
	p.picture(pic, img)
}

// Short windows keep the name and folder in separate columns. Reserve
// space for both even if one has a long name.
func (p painter) projectLabel(r image.Rectangle, it sheetRow, note string, fg uint32) {
	name, path := r, r
	if r.Dy() <= sheetRowH {
		path.Min.X += r.Dx() * 2 / 5
		name.Max.X = path.Min.X - 12
	} else {
		name.Min.Y += 4
		name.Max.Y = (r.Min.Y + r.Max.Y) / 2
		path.Min.Y = name.Max.Y
		path.Max.Y -= 4
	}
	tint := uint32(theme.Quiet)
	if it.off != "" {
		tint = theme.Warn
	}
	p.own().text(name, it.label, theme.Body, fg, true)
	p.text(path, note, theme.Small, tint, false)
}
