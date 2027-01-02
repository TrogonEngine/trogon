package ui

// StringID identifies a localized resource loaded before the first frame.
// Zero means that the corresponding HUD layer is absent.
type StringID uint16

// IconID selects preloaded artwork. Zero means no icon.
type IconID uint8

type span struct{ offset, size uint16 }
type packetRow struct {
	key, text         span
	kind              Kind
	value             float32
	disabled, hovered bool
}

// Packet is the game UI handoff between the serial update and draw halves.
// Its text arena belongs to the packet, including after a value copy.
// The simulation never publishes Go strings or widget pointers here.
type Packet struct {
	Objective       StringID
	Prompt          StringID
	Subtitle        StringID
	Caption         StringID
	Carried         IconID
	Fade            uint8 // HUD fade, from fully visible (0) to hidden (255).
	document        Document
	title, subtitle span
	rows            [12]packetRow
	count, focus    int
	used            uint16
	arena           [4096]byte
}

// HasHUD reports whether any HUD layer is present, even while faded out.
func (p *Packet) HasHUD() bool {
	return p.Objective != 0 || p.Prompt != 0 || p.Subtitle != 0 || p.Caption != 0 || p.Carried != 0
}

func (p *Packet) put(s string) span {
	if len(s) > len(p.arena)-int(p.used) {
		p.used = uint16(len(p.arena) + 1)
		return span{}
	}
	r := span{p.used, uint16(len(s))}
	copy(p.arena[p.used:], s)
	p.used += r.size
	return r
}

func (p *Packet) text(s span) string { return string(p.arena[s.offset : s.offset+s.size]) }

// Pack replaces the previous frame. Set any HUD fields after packing
// the panel. Overflow clears the packet so a translated string is never
// truncated in the middle of a code point.
func (p *Packet) Pack(panel Panel) bool {
	*p = Packet{}
	if panel.Count < 0 || panel.Count > len(p.rows) {
		return false
	}
	p.title, p.subtitle = p.put(panel.Title), p.put(panel.Subtitle)
	p.document = panel.Document
	p.count, p.focus = panel.Count, panel.Focus
	for i, r := range panel.Items[:panel.Count] {
		p.rows[i] = packetRow{p.put(r.Key), p.put(r.Text), r.Kind, r.Value, r.Disabled, r.Hovered}
	}
	if int(p.used) > len(p.arena) {
		*p = Packet{}
		return false
	}
	return true
}

// Panel reconstructs labels on the presentation side only on a change.
func (p *Packet) Panel() Panel {
	out := Panel{Document: p.document, Title: p.text(p.title), Subtitle: p.text(p.subtitle), Focus: p.focus}
	for _, r := range p.rows[:p.count] {
		out.Add(Item{Key: p.text(r.key), Text: p.text(r.text), Kind: r.kind, Value: r.value, Disabled: r.disabled, Hovered: r.hovered})
	}
	return out
}
