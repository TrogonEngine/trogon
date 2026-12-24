// Package ui defines the game screens shared by graphical and null hosts.
// A Panel is a vertical list of at most 12 rows. Label is a single line,
// RichText is dialogue text that can wrap to two lines, and Progress is a
// read-only loading bar. Button, Slider and Toggle are interactive controls
// for menus and settings. Their keys identify actions across locale changes.
// Document describes a scrollable page with navigation controls.
//
// Packet owns 4096 bytes shared by panel titles, keys and text. HUD layers
// use preloaded IDs for the interaction prompt, objective, carried icon,
// subtitle and sound caption. Hosts apply the HUD fade without taking focus.
// Layout, shaping and rendering belong to the presentation host.
package ui

type Kind uint8

const (
	Label Kind = iota
	Button
	Slider
	Toggle
	Progress
	RichText
)

type Item struct {
	Key      string
	Kind     Kind
	Text     string
	Value    float32
	Disabled bool
	Hovered  bool
}

// Document describes the visible run of labels at the start of a panel.
// Offset is zero based. A zero Total selects the regular menu layout.
type Document struct {
	Offset, Visible, Total int
}

// Panel describes the rows packed for presentation. Count is the length
// of the active prefix. A negative Focus means no focused row.
type Panel struct {
	Title, Subtitle string
	Document        Document
	Items           [12]Item
	Count, Focus    int
}

func (p *Panel) Add(i Item) {
	p.Items[p.Count] = i
	p.Count++
}

// Interactive reports whether the control can receive pointer input.
func (i Item) Interactive() bool {
	return !i.Disabled && (i.Kind == Button || i.Kind == Slider || i.Kind == Toggle)
}

// Action returns the stable key of an enabled control, or an empty string
// for a passive, disabled or absent row.
func (p *Panel) Action(row int) string {
	if row < 0 || row >= p.Count || row >= len(p.Items) || !p.Items[row].Interactive() {
		return ""
	}
	return p.Items[row].Key
}

// Host receives a complete frame through ShowPacket. Hosts retaining a
// packet after the call must copy it by value. Show accepts panels alone.
type Host interface {
	ShowPacket(*Packet)
	Show(Panel)
}

// Hover changes only how a control is painted. Activation still uses Focus
// unless an explicit click hits another control.
func (p *Panel) Hover(row int) {
	for i := range p.Count {
		item := &p.Items[i]
		item.Hovered = i == row && item.Interactive()
	}
}

// CanvasScale returns physical pixels per logical game UI pixel. Retain
// the full 1280 by 720 canvas even when OS and user scaling compound.
func CanvasScale(width, height int, dpi, preference float32) float32 {
	if width <= 0 || height <= 0 {
		return 0
	}
	if !(dpi > 0) {
		dpi = 1
	}
	if !(preference > 0) {
		preference = 1
	}
	return min(dpi*preference, float32(width)/1280, float32(height)/720)
}
