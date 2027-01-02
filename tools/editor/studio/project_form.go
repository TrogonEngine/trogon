package studio

import (
	"image"
	"path/filepath"
	"sort"
	"strings"

	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

const (
	templateRowH = 64
	projectFormH = 380
)

func (e *studio) paintTemplateOption(p painter, r image.Rectangle, it sheetRow, i int) {
	s := e.sheet
	on := i == s.index
	mid := (r.Min.Y + r.Max.Y) / 2
	switch {
	case on:
		p.box(r, 6, theme.Selected, theme.Jade)
		p.icon("check", r.Max.X-21, mid, 16, theme.Jade)
	case p.over(r):
		p.box(r, 6, theme.Steel, theme.Steel)
	}
	x := r.Min.X + 10
	s.setup.pictures.thumbnail(p, image.Rect(x, mid-23, x+92, mid+23), it.id)
	p.text(image.Rect(x+108, mid-22, r.Max.X-40, mid), it.label, theme.Body, theme.Bright, true)
	p.text(image.Rect(x+108, mid, r.Max.X-40, mid+22), it.note, theme.Small, theme.Soft, false)
	p.register(r, button{name: it.label, role: "listitem", value: it.note, selected: on, field: "sheet/template/" + it.id, do: func() { e.runRow(it) }})
}

func (e *studio) paintProjectForm(p painter, x, right, y int) {
	s := e.sheet
	d, t := s.setup, e.template()
	p.hline(x, right, y, theme.Seam)
	y += 16
	d.pictures.thumbnail(p, image.Rect(x, y, x+144, y+72), t.ID)
	change := action{label: "Change template"}
	switchAt := right - p.actionWidth(change)
	p.text(image.Rect(x+160, y+4, switchAt-8, y+30), t.Name, theme.Body, theme.Bright, true)
	p.paragraph(x+160, switchAt-8, y+32, t.About, theme.Soft, 2)
	p.button(image.Rect(switchAt, y+20, right, y+20+ctlH), change, button{field: "sheet/newproject/template", do: func() {
		d.name = s.text
		e.chooseTemplate(d, func() { e.nameProject(d) })
	}})

	y += 90
	p.text(image.Rect(x, y, right, y+22), s.ask, theme.Body, theme.Soft, true)
	e.paintSheetInput(p, image.Rect(x, y+26, right, y+60))
	name := strings.TrimSpace(s.text)
	problem := s.problem
	if problem == "" && s.text != "" {
		problem = projectNameProblem(name)
	}
	if problem != "" {
		p.paragraph(x, right, y+63, problem, theme.Warn, 2)
	}
	y += 100
	p.text(image.Rect(x, y, right, y+22), "Project folder", theme.Body, theme.Soft, true)
	dir := d.dir
	if projectNameProblem(name) == "" {
		dir = filepath.Join(dir, name)
	}
	folder := action{icon: "assets", label: "Other folder"}
	left := right - p.actionWidth(folder)
	p.button(image.Rect(left, y+26, right, y+26+ctlH), folder, button{value: dir, tip: dir, field: "sheet/foot/Other folder", do: func() {
		d.name = s.text
		e.projectFolders(d.dir, d)
	}})
	p.folderPath(image.Rect(x, y+26, left-12, y+26+ctlH), shortPath(dir))
}

// Keep the leaf visible in a long destination, including non-ASCII names.
func (p painter) folderPath(r image.Rectangle, path string) {
	p = p.own()
	if p.width(path, theme.Body, false) > r.Dx() {
		v := []rune(path)
		i := sort.Search(len(v), func(i int) bool { return p.width("…"+string(v[i:]), theme.Body, false) <= r.Dx() })
		path = "…" + string(v[i:])
	}
	p.text(r, path, theme.Body, theme.Bright, false)
}
