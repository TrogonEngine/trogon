package ui

import "image"

// Mission is the editor-owned state for the three-column agent workspace.
// Trace includes only actual events from this editor session.
type Mission struct {
	Focus, Attach, Auto, HasResult bool
	Tab                            int
	Trace                          []string
	Failure                        bool
	Pivot                          image.Point
	Status, Result, Target         string
}

type MissionLayout struct {
	Left, Bottom, Goal, Submit, Agents, Hierarchy, Assets, Codex, Claude, Run, Sweep, Result, Explain, Attach, Auto, Detail, Prev, Next, Compare, Original, Accept, Reject, Feed, Body image.Rectangle
	Tabs                                                                                                                                                                               [3]image.Rectangle
}

func (p Editor) MissionControls() MissionLayout {
	var b MissionLayout
	l, _, bottom := p.Dock.Sizes(p.Width, p.Height)
	y := p.Height - bottom
	b.Left = image.Rect(0, EditorTop, l, y)
	b.Bottom = image.Rect(0, y, p.Width, p.Height)
	c := p.Controls()
	x := MenuStart + len(p.Menu.Groups)*MenuTab + 10
	end := p.Width - 16
	for _, r := range []image.Rectangle{c.Playtests, c.Undo, c.Play} {
		if !r.Empty() {
			end = min(end, r.Min.X-12)
		}
	}
	if end-x < 254 {
		// Compact widths keep the field in place of the last menu labels.
		x = max(108, end-330)
	}
	b.Goal = image.Rect(x, 9, end-92, 45)
	b.Submit = image.Rect(end-90, 9, end, 45)
	b.Agents = image.Rect(8, 96, l/3, 130)
	b.Hierarchy = image.Rect(l/3, 96, 2*l/3+8, 130)
	b.Assets = image.Rect(2*l/3+8, 96, l-8, 130)
	mid := l / 2
	b.Codex = image.Rect(12, 143, mid-3, 178)
	b.Claude = image.Rect(mid+3, 143, l-12, 178)
	b.Run = image.Rect(12, 221, mid-3, 256)
	b.Sweep = image.Rect(mid+3, 221, l-12, 256)
	b.Result = image.Rect(12, 267, l-12, 319)
	b.Explain = image.Rect(12, 328, l-12, 363)
	b.Detail = image.Rect(12, y-48, l-12, y-13)
	if y >= 484 {
		b.Attach = image.Rect(12, 380, l-12, 413)
	}
	if y >= 520 {
		b.Auto = image.Rect(12, 418, l-12, 451)
	}
	b.Prev = image.Rect(12, 266, 49, 299)
	b.Next = image.Rect(l-49, 266, l-12, 299)
	b.Compare = image.Rect(12, 308, l-12, 343)
	b.Original = image.Rect(12, 352, l-12, 387)
	if y < 443 {
		b.Detail = image.Rectangle{}
	}
	v := p.Dock.Viewport(p.Width, p.Height)
	w := min(368, v.Dx()-12)
	if w >= 164 {
		a := v.Min.X + (v.Dx()-w)/2
		b.Accept = image.Rect(a, y-59, a+w/2-3, y-22)
		b.Reject = image.Rect(a+w/2+3, y-59, a+w, y-22)
	}
	for i := range b.Tabs {
		b.Tabs[i] = image.Rect(12+i*140, y, 152+i*140, y+35)
	}
	b.Feed = image.Rect(0, y+36, p.Width, p.Height-26)
	b.Body = b.Feed.Inset(8)
	return b
}
