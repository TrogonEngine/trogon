package studio

import (
	"image"
	"path"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/panels/browser"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

const fileFormHeight = 342

type fileNameForm struct {
	folder, original string
	kind, ext        string // for files and folders created from the asset panel
	pictures         projectHome
}

// Validate the same path the writer will receive. Existence and permission
// checks belong to the save operation, never to the paint loop.
func (f *fileNameForm) destination(text string) (string, string) {
	var name string
	var err error
	switch f.kind {
	case "move":
		name, err = browser.MoveTarget(f.original, text)
	case "":
		name, err = project.SceneName(strings.TrimSpace(text), f.folder)
	default:
		name, err = assetName(text, f.folder, f.ext)
	}
	if err != nil {
		return "", sentence(err)
	}
	if name == f.original {
		return name, "Choose a different name for the copy."
	}
	return name, ""
}

func (e *studio) paintFileForm(p painter, left, right, y int) {
	s := e.sheet
	f := s.fileForm
	p.hline(left, right, y, theme.Seam)
	y += 14
	if f.original == "" && (f.kind == "" || f.kind == "scene") {
		f.pictures.thumbnail(p, image.Rect(left, y, left+132, y+66), "empty")
		p.text(image.Rect(left+148, y+6, right, y+32), "Starter scene", theme.Body, theme.Bright, true)
		p.text(image.Rect(left+148, y+32, right, y+56), "Includes a floor, a cube and sunlight.", theme.Small, theme.Soft, false)
	} else {
		icon, title, about := "scene-file", path.Base(f.original), "The copy includes your edits. The original keeps its last saved version."
		switch f.kind {
		case "folder":
			icon, title, about = "assets", "Folder", "Organize files in a new project folder."
		case "material":
			icon, title, about = "shaded-lit", "Material", "Start with a light grey material. You can adjust the colour and surface later."
		case "screen":
			icon, title, about = "screen", "Blank screen", "The new screen opens in UI Design."
		case "move":
			icon, title, about = assetKinds[kindOf(f.original)].icon, f.original, "Choose an existing folder. Review linked files before moving."
		}
		p.box(image.Rect(left, y+7, left+52, y+59), 8, theme.Selected, theme.Selected)
		p.icon(icon, left+26, y+33, 22, theme.Jade)
		p.named(f.original != "").text(image.Rect(left+66, y+6, right, y+32), title, theme.Body, theme.Bright, true)
		p.paragraph(left+66, right, y+32, about, theme.Soft, 2)
	}
	y += 80
	p.text(image.Rect(left, y, right, y+22), s.ask, theme.Body, theme.Soft, true)
	field := image.Rect(left, y+26, right, y+60)
	if s.text != "" {
		field.Max.X -= 40
		p.button(image.Rect(right-34, y+26, right, y+60), action{icon: "close"}, button{name: "Clear name", tip: "Clear name", field: "sheet/" + s.name + "/clear", do: func() { e.editSheet("") }})
	}
	e.paintSheetInput(p, field)
	name, problem := f.destination(s.text)
	switch {
	case s.problem != "":
		problem = s.problem
	case s.text == "" || f.kind == "move" && f.original == s.text:
		problem = ""
	}
	if problem != "" {
		p.paragraph(left, right, y+66, problem, theme.Warn, 2)
	} else {
		hint := "Studio adds .scene automatically."
		switch f.kind {
		case "folder":
			hint = "Use / to create subfolders."
		case "screen", "material":
			hint = "Studio adds " + f.ext + " automatically."
		case "move":
			hint = "Enter a project-relative path. Keep the original extension."
		}
		p.text(image.Rect(left, y+63, right, y+86), hint, theme.Small, theme.Quiet, false)
	}
	if name == "" && f.kind == "move" {
		name = "—"
	}
	if name == "" {
		name = folderName(f.folder)
		if f.folder == "." {
			name = e.say("Project folder")
		}
	}
	y += 102
	p.box(image.Rect(left, y, right, y+36), 5, theme.Coal, theme.Seam)
	p.icon("assets", left+18, y+18, 16, theme.Quiet)
	end := p.text(image.Rect(left+36, y, right-96, y+36), "Destination", theme.Small, theme.Quiet, true)
	p.folderPath(image.Rect(end+14, y, right-12, y+36), name)
}
