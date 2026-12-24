package ui

import "image"

// Lab is a snapshot. Neither model processes nor project data enter the painter.
type Lab struct {
	Mission                                                *Mission
	Provider                                               string
	Editing, Busy, CanSend, CanApply, Available, Reviewing bool
	Primary, Secondary, Action, Copy                       string
	Context, Summary, Notice, Prompt                       string
	Caret, Anchor                                          int
	Rows                                                   []LabRow
	First, Selected, Scroll                                int
	Details                                                []string
	Sweep                                                  bool
}

type LabRow struct {
	Name, Value, Status string
}

type LabLayout struct {
	Panel, Close, Provider, Tests, Edits, Primary, Secondary, Prompt, List, Detail, Action, Copy, Back image.Rectangle
}

const LabRowHeight = 31

func LabBounds(w, h int, editing bool) LabLayout {
	left := max(0, w-464)
	p := LabLayout{Panel: image.Rect(left, EditorTop, w, h)}
	x, r := left+16, w-16
	mid := (x + r) / 2
	p.Provider = image.Rect(r-208, EditorTop+9, r-60, EditorTop+41)
	p.Close = image.Rect(r-50, EditorTop+9, r, EditorTop+41)
	p.Tests = image.Rect(x, EditorTop+49, mid, EditorTop+85)
	p.Edits = image.Rect(mid, EditorTop+49, r, EditorTop+85)
	y := EditorTop + 128
	if h < 545 {
		y -= 30
	}
	if editing && h >= 480 {
		p.Prompt = image.Rect(x, y, r, y+38)
		y += 48
	}
	p.Primary = image.Rect(x, y, mid-4, y+35)
	p.Secondary = image.Rect(mid+4, y, r, y+35)
	y += 76
	count := min(9, max(1, (h-y-241)/LabRowHeight))
	if editing {
		count = min(count, 3)
	}
	p.List = image.Rect(x, y, r, y+count*LabRowHeight)
	y = p.List.Max.Y + 12
	if h > y+104 {
		p.Detail = image.Rect(x, y, r, h-98)
	}
	p.Action = image.Rect(x, h-87, mid-4, h-51)
	p.Copy = image.Rect(mid+4, h-87, r, h-51)
	if editing {
		p.Copy.Max.X = r - 59
		p.Back = image.Rect(r-53, h-87, r, h-51)
	}
	return p
}

const LabLineHeight = 20

func (p LabLayout) Lines() int { return max(0, (p.Detail.Dy()-14)/LabLineHeight) }
func (p LabLayout) Page() int  { return p.List.Dy() / LabRowHeight }

// RangeStrip shares its hit target with the renderer. Hide it when a
// long diagnosis needs the space, or on short windows.
func (p LabLayout) RangeStrip(m *Lab) image.Rectangle {
	if !m.Sweep || m.Editing || m.Busy || len(m.Rows) == 0 || p.Detail.Dy() < len(m.Details)*LabLineHeight+96 {
		return image.Rectangle{}
	}
	r := p.Detail.Inset(12)
	return image.Rect(r.Min.X, r.Max.Y-52, r.Max.X, r.Max.Y-22)
}
