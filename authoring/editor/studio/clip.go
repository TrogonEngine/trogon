package studio

import (
	"fmt"
	"image"
	"path"

	"github.com/trogonengine/trogon/authoring/editor/panels/character"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

type clipPicker struct {
	items   []character.ClipChoice
	index   int
	warning string
}

func (c *clipPicker) current() character.ClipChoice { return c.items[c.index] }

func (e *studio) browseClips() {
	c := &e.char
	lines := c.ed.Preset().Lines
	if e.play != nil || !c.on || c.draft != nil || len(lines) == 0 {
		return
	}
	c.line = min(c.line, len(lines)-1)
	items, err := c.ed.Clips()
	picker := &clipPicker{items: items}
	if err != nil {
		picker.warning = err.Error()
	}
	if attached := lines[c.line].Clip; attached != nil {
		for i, item := range items {
			if item.Name == attached.Name && item.Source == attached.Source {
				picker.index = i
				break
			}
		}
	}
	c.clips = picker
	e.status = "Motion clips    /    Up and Down to choose, " + functionKey(e.options().PlayKey) + " to preview, Enter to apply"
}

func (e *studio) clipKey(k platform.Key) {
	list := e.char.clips
	n := len(list.items)
	switch k {
	case platform.KeyEscape, platform.KeyI:
		e.char.clips = nil
		e.status = "Character"
	case platform.KeyUp, platform.KeyDown:
		if n == 0 {
			return
		}
		dir := 1
		if k == platform.KeyUp {
			dir = -1
		}
		list.index = (list.index + n + dir) % n
	case platform.KeyEnter:
		if n > 0 {
			chosen := list.current()
			e.attachClip(&chosen)
		}
	}
}

func (e *studio) attachClip(choice *character.ClipChoice) {
	c := &e.char
	lines := c.ed.Preset().Lines
	if e.play != nil || !c.on || c.line >= len(lines) {
		return
	}
	if err := c.ed.SetClip(lines[c.line].ID, choice); err != nil {
		if c.clips != nil {
			c.clips.warning = err.Error()
		}
		e.fail(err)
		return
	}
	c.clips = nil
	e.status = "Motion clip removed    /    Ctrl+Z to undo"
	if choice != nil {
		e.status = "Applied " + choice.Name + "    /    Ctrl+Z to undo"
	}
}

func (e *studio) paintMotion(p painter, dock image.Rectangle, y int, l character.Line) int {
	x, z := dock.Min.X+pad, dock.Max.X-pad
	if e.play != nil {
		if l.Clip != nil {
			return p.pair(x, z, y, "Motion", l.Clip.Name, theme.Jade)
		}
		return y
	}
	y = p.section(dock, y, "Motion clip", "")
	label := "No clip selected"
	if l.Clip != nil {
		label = fmt.Sprintf("%s   ·   %s", l.Clip.Name, clock(l.Clip.Duration()))
	}
	p.text(image.Rect(x, y, z, y+22), label, theme.Small, theme.Soft, false)
	y += 26
	end := z
	if l.Clip != nil {
		end -= 82
		p.button(image.Rect(end+5, y, z, y+ctlH), action{label: "Remove"}, button{field: "clip/remove", do: func() { e.attachClip(nil) }})
	}
	p.button(image.Rect(x, y, end, y+ctlH), action{label: "Choose clip", key: "I"}, button{field: "clip/browse", do: e.browseClips})
	y += ctlH + 5
	mid := (x + z) / 2
	for i, key := range []platform.Key{platform.KeyK, platform.KeyF} {
		r := image.Rect(x, y, mid-2, y+ctlH)
		if i == 1 {
			r.Min.X, r.Max.X = mid+2, z
		}
		b := press(key, false)
		b.name = []string{"Body keys", "Face keys"}[i]
		a := action{label: b.name, key: []string{"K", "F"}[i]}
		if p.actionWidth(a) > r.Dx() {
			a.label = []string{"Body", "Face"}[i]
			b.tip = b.name
			if p.actionWidth(a) > r.Dx() {
				a.key = ""
			}
		}
		p.button(r, a, b)
	}
	return y + ctlH + 6
}

func (e *studio) paintClips(p painter, dock image.Rectangle) {
	list := e.char.clips
	x, z := dock.Min.X+pad, dock.Max.X-pad
	n := len(list.items)
	y := p.panel(dock, "Motion clips", fmt.Sprint(n)) + 6
	bottom := dock.Max.Y - pad - ctlH
	p.button(image.Rect(x, bottom, (x+z)/2-3, bottom+ctlH), action{label: "Cancel", key: "Esc"}, press(platform.KeyEscape, false))
	p.button(image.Rect((x+z)/2+3, bottom, z, bottom+ctlH), action{label: "Apply", primary: true, off: n == 0}, press(platform.KeyEnter, false))
	bottom -= ctlH + 6
	p.button(image.Rect(x, bottom, z, bottom+ctlH), action{label: "Preview on copy", icon: "play", key: functionKey(e.options().PlayKey), off: n == 0}, press(keyPlay, false))
	if n > 0 {
		count := max(1, (bottom-y-146)/rowH)
		start := list.index / count * count
		for i := start; i < min(start+count, n); i++ {
			item := list.items[i]
			p.row(image.Rect(dock.Min.X+6, y, dock.Max.X-6, y+rowH-2), entryRow{label: item.Name, note: path.Base(item.Source), selected: i == list.index, icon: "play"}, button{field: fmt.Sprintf("clip/select/%d", i), do: func() { list.index = i }})
			y += rowH
		}
		p.scroll(dock.Max.X-5, dock.Min.Y+headH+6, y, start, count, n)
		y = p.paragraph(x, z, y+10, list.current().Source, theme.Quiet, 2)
		if n > count {
			y = p.pair(x, z, y, "Up / Down", fmt.Sprintf("%d of %d", list.index+1, n), theme.Soft)
		}
	} else {
		y = p.paragraph(x, z, y+12, "No clips yet. Put a glTF or GLB file with its data inside into the animations folder, then open this list again.", theme.Soft, 5)
	}
	if list.warning != "" {
		p.paragraph(x, z, y+8, list.warning, theme.Danger, 4)
	} else if n > 0 {
		p.paragraph(x, z, y+8, "The clip follows the line clock. Applying it preserves dialogue and body keys.", theme.Soft, 4)
	}
}
