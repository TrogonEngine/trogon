package studio

import (
	"fmt"
	"image"
	"path/filepath"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

func targetNote(t project.Target) string {
	switch t.OS {
	case "js":
		return "Serve index.html over HTTPS or localhost"
	case "android":
		return "Trogon Go, Android SDK and Java required"
	case "ios":
		return "Requires Trogon Go, macOS and Xcode"
	case "darwin":
		return "macOS asks before opening an unsigned game"
	}
	return "64-bit desktop application"
}

const targetPitch = 38

func buildOptionsHeight() int {
	return max(320, 54+targetPitch*len(project.Targets))
}

// Target rows use the normal sheet cursor. The check stays on the chosen
// target until the new one is confirmed with Enter or a click.
func (e *studio) paintBuildOptions(p painter, r image.Rectangle) {
	b, s := &e.flow.build, e.sheet
	s.top, s.shown = 0, len(s.all)
	n := len(project.Targets)
	x, y, right := r.Min.X, r.Min.Y, r.Max.X
	divider := x + 220
	p.hline(x, right, y, theme.Seam)
	p.vline(divider, y+14, r.Max.Y-14, theme.Seam)
	p.text(image.Rect(x, y+8, divider-12, y+36), "Target platform", theme.Body, theme.Soft, true)
	for i, it := range s.all[:n] {
		at := y + 40 + i*targetPitch
		box := image.Rect(x, at, divider-14, at+targetPitch-4)
		fg := uint32(theme.Soft)
		switch {
		case it.mark:
			p.box(box, 5, theme.Selected, theme.Selected)
			p.icon("check", box.Max.X-16, at+17, 14, theme.Jade)
			fg = theme.Bright
		case p.over(box) || s.index == i:
			p.box(box, 5, theme.Steel, theme.Bevel)
		}
		p.text(image.Rect(x+10, at, box.Max.X-28, box.Max.Y), it.label, theme.Body, fg, it.mark)
		p.register(box, button{field: "sheet/build/" + it.id, role: "listitem", name: it.label, value: it.note, selected: it.mark, do: func() { e.runRow(it) }})
	}
	x = divider + 18
	target := s.all[b.target]
	p.icon("screen", x+9, y+23, 17, theme.Jade)
	p.text(image.Rect(x+28, y+9, right, y+37), target.label, theme.Title, theme.Bright, true)
	p.paragraph(x, right, y+42, target.note, theme.Soft, 2)
	p.hline(x, right, y+88, theme.Seam)
	draw := func(i, at int, icon string, primary bool) {
		it := s.all[i]
		a := action{icon: icon, label: it.label, primary: primary}
		box := image.Rect(x, at, x+p.actionWidth(a), at+ctlH)
		if s.index == i {
			p.box(box.Inset(-2), 6, theme.Jade, theme.Jade)
		}
		p.button(box, a, button{name: it.label, field: "sheet/build/" + it.id, value: it.note, tip: it.note, do: func() { e.runRow(it) }})
	}
	p.text(image.Rect(x, y+97, right, y+122), "Output folder", theme.Body, theme.Soft, true)
	p.folderPath(image.Rect(x, y+124, right, y+148), shortPath(b.out))
	draw(n, y+158, "assets", false)
	p.hline(x, right, y+206, theme.Seam)
	if e.game.dir == "" {
		p.icon("warning", x+8, y+232, 16, theme.Warn)
		p.paragraph(x+24, right, y+222, "Choose a Go program before building.", theme.Warn, 2)
		draw(n+1, y+266, "settings", true)
	} else {
		p.text(image.Rect(x, y+218, right, y+242), "Game program", theme.Body, theme.Soft, true)
		dir := e.game.dir
		if rel, err := filepath.Rel(e.root, dir); err == nil && filepath.IsLocal(rel) {
			dir = rel
		}
		p.folderPath(image.Rect(x, y+246, right, y+272), dir)
	}
}

func (b *gameBuild) progress() string {
	if b.total > 0 {
		return fmt.Sprintf("%d of %d", b.done, b.total)
	}
	return ""
}

// Only file copying reports a total. Keep indeterminate stages textual.
func (e *studio) paintBuildProgress(p painter, r image.Rectangle) {
	b := &e.flow.build
	x, y, right := r.Min.X, r.Min.Y, r.Max.X
	target := project.Targets[b.target]
	p.hline(x, right, y, theme.Seam)
	icon, ink, dir := "screen", uint32(theme.Jade), b.out
	switch {
	case b.failed != nil:
		icon, ink = "warning", theme.Warn
	case !b.running():
		icon, dir = "check", b.folder
	}
	p.icon(icon, x+9, y+24, 17, ink)
	p.text(image.Rect(x+28, y+10, right, y+38), target.Label, theme.Body, theme.Bright, true)
	if b.running() {
		count := b.progress()
		p.text(image.Rect(x, y+43, right-118, y+70), b.step, theme.Body, theme.Soft, false)
		if count != "" {
			p.put(image.Rect(right-118, y+43, right, y+70), count, theme.Body, theme.Jade, true, alignRight)
			track := image.Rect(x, y+80, right, y+87)
			p.box(track, 3, theme.Steel, theme.Steel)
			track.Max.X = x + track.Dx()*max(0, min(b.done, b.total))/b.total
			if !track.Empty() {
				p.box(track, 3, theme.Jade, theme.Jade)
			}
		} else {
			p.own().text(image.Rect(x, y+72, right, y+96), shortPath(dir), theme.Small, theme.Quiet, false)
		}
		return
	}
	p.text(image.Rect(x, y+42, right, y+62), "Output folder", theme.Small, theme.Quiet, false)
	p.folderPath(image.Rect(x, y+65, right, y+90), shortPath(dir))
	p.hline(x, right, r.Max.Y-1, theme.Seam)
}

// A background build stays one click away while its window is closed.
func (e *studio) paintBuildStatus(p painter, x, y int) int {
	b := &e.flow.build
	if !b.running() || e.sheet != nil || e.canBuildGame() != nil || e.conflict != nil || e.noticed() {
		return x
	}
	label := p.say("Building…")
	if count := b.progress(); count != "" {
		label += "  " + p.say(count)
	}
	r := image.Rect(x, y+5, x+p.own().width(label, theme.Small, true)+24, y+footH-5)
	p.box(r, 5, theme.Selected, theme.Selected)
	p.own().put(r, label, theme.Small, theme.Jade, true, alignMid)
	p.register(r, button{field: "build/status", name: "Build game", value: b.step, tip: b.step, do: e.showBuild})
	return r.Max.X + 12
}
