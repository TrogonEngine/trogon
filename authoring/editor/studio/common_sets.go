package studio

import (
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"slices"
	"strings"
	"unicode/utf8"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

const maxSets = 12

// setsMenu lists the selections that have a name. They are kept with the
// saved views, for this person only.
func (e *studio) setsMenu(at image.Point) {
	if !e.canMenu() || !e.remembers() {
		e.fail(errors.New("stop Play first"))
		return
	}
	c := e.cameras()
	items := []popupItem{{action{icon: "add", label: "Name this selection", off: e.none() || len(c.Sets) >= maxSets || c.broken != nil}, e.nameSet}}
	var remove []popupItem
	for i, s := range c.Sets {
		items = append(items, popupItem{action{icon: "selection", label: s.Name, rule: i == 0}, func() { e.recallSet(s) }})
		remove = append(remove, popupItem{action{icon: "trash", label: s.Name}, func() {
			c.Sets = slices.DeleteFunc(slices.Clone(c.Sets), func(o project.NamedSelection) bool { return o.Name == s.Name })
			e.status = "Deleted the name " + s.Name + "    /    The objects stay"
			if err := e.storeCameras(true); err != nil {
				e.fail(err)
			}
		}})
	}
	if len(remove) > 0 {
		items = append(items, popupItem{action{icon: "trash", label: "Delete a name", rule: true}, func() { e.showMenu("Delete which name?", at, remove) }})
	}
	e.showMenu("Named selections", at, items)
}

func (e *studio) recallSet(s project.NamedSelection) {
	ids := slices.DeleteFunc(slices.Clone(s.Objects), func(id uuid.UUID) bool { return e.at(id) < 0 })
	if len(ids) == 0 {
		e.fail(fmt.Errorf("the objects of %s are gone", s.Name))
		return
	}
	e.selectIDs(ids)
	e.status = "Selected " + s.Name
	if gone := len(s.Objects) - len(ids); gone > 0 {
		e.status += fmt.Sprintf("    /    %d of them are gone", gone)
	}
}

func (e *studio) nameSet() {
	scene, c, ids := e.scene, e.cameras(), e.selection()
	d := &dialogueDraft{heading: "Name this selection", note: "Only you see these names. A name that is there is replaced."}
	d.values[0] = strings.TrimLeft(e.current().name, "~*! ")
	d.rename = func(name string) error {
		switch {
		case name == "":
			return errors.New("Type a name.")
		case utf8.RuneCountInString(name) > 40:
			return errors.New("Use up to 40 characters.")
		case e.scene != scene:
			return errors.New("The scene changed. Close this and try again.")
		}
		before := c.Sets
		c.Sets = append(slices.DeleteFunc(slices.Clone(c.Sets), func(s project.NamedSelection) bool { return s.Name == name }), project.NamedSelection{Name: name, Objects: ids})
		if err := e.storeCameras(true); err != nil {
			c.Sets = before
			return err
		}
		e.status = "Named " + count(len(ids)) + "    /    " + name
		return nil
	}
	d.focus(0)
	e.char.draft = d
	e.buttons, e.access.order = nil, nil
	e.painted = image.Point{}
}

// The colour marks of rows. The scene stores the index.
var rowColours = []struct {
	name string
	ink  uint32
}{{"No mark", 0}, {"Red", 0xe5645e}, {"Orange", 0xe89a4b}, {"Yellow", 0xe3cf5a}, {"Green", 0x6cc070}, {"Blue", 0x5b9be8}, {"Purple", 0xa983e0}, {"Pink", 0xe07fb4}}

func (n *node) markInk() uint32 {
	if int(n.label) < len(rowColours) {
		return rowColours[n.label].ink
	}
	return 0
}

type colourBody struct{ index int }

func (e *studio) colourMenu(at image.Point) {
	if err := e.canEditObjects(); err != nil {
		e.fail(err)
		return
	}
	e.showBody("Colour mark", at, &colourBody{int(e.current().label)})
}

func (e *studio) setColour(i int) {
	do := func() {
		err := e.canEditObjects()
		if err == nil {
			err = e.setInfo("Colour mark", e.selection(), 2, core.UintValue(uint64(i)))
		}
		status := "Marked " + strings.ToLower(rowColours[i].name)
		if i == 0 {
			status = "Mark removed"
		}
		e.edited(e.current().id, err, status)
	}
	e.repeatable("Colour mark", do)
	do()
}

func (b *colourBody) paint(e *studio, p painter, m *popup) {
	const cell = 30
	r := p.sheet(m, image.Pt(cell*len(rowColours), cell))
	b.index = min(b.index, len(rowColours)-1)
	for i, c := range rowColours {
		at := image.Rect(r.Min.X+cell*i, r.Min.Y, r.Min.X+cell*(i+1), r.Min.Y+cell)
		if i == b.index || p.over(at) {
			p.box(at.Inset(1), 5, theme.Selected, theme.Bevel)
		}
		if i == 0 {
			p.icon("close", at.Min.X+cell/2, at.Min.Y+cell/2, 14, theme.Soft)
		} else {
			p.box(at.Inset(8), 7, c.ink, c.ink)
		}
		p.register(at, button{name: c.name, role: "menuitem", field: "menu/colour/" + c.name, tip: c.name, selected: i == int(e.current().label), do: func() {
			e.closeMenu()
			e.setColour(i)
		}})
	}
}

func (b *colourBody) key(e *studio, key platform.Key, _ bool) {
	switch key {
	case platform.KeyLeft, platform.KeyUp:
		b.index = (b.index + len(rowColours) - 1) % len(rowColours)
	case platform.KeyRight, platform.KeyDown, platform.KeyTab:
		b.index = (b.index + 1) % len(rowColours)
	case platform.KeyEnter, platform.KeyNumpadEnter:
		e.closeMenu()
		e.setColour(b.index)
	}
}

func (b *colourBody) text(*studio, rune) {}
func (b *colourBody) leave(*studio)      {}

// An addDrag carries a row of the Add menu into the view.
type addDrag struct {
	label    string
	from, at image.Point
	moved    bool
	click    func() // when it never moved
}

func (e *studio) addDrag() *addDrag {
	if e.drag == nil {
		return nil
	}
	return e.drag.add
}

func (e *studio) moveAdd(d *addDrag, pt image.Point) {
	if far := pt.Sub(d.from); !d.moved && far.X*far.X+far.Y*far.Y < 5*5 {
		return
	}
	if !d.moved {
		d.moved = true
		e.closeMenu()
	}
	d.at = pt
	e.status = "Drop " + d.label + " in the view    /    Esc cancels"
	if pt.In(e.viewRect(e.size)) {
		e.status = "Add " + d.label + " here    /    Esc cancels"
	}
	e.painted = image.Point{}
}

func (e *studio) dropAdd(d *addDrag) {
	e.painted = image.Point{}
	if !d.moved {
		d.click()
		return
	}
	if !d.at.In(e.viewRect(e.size)) {
		e.status = "Nothing added"
		return
	}
	at := d.at
	for _, it := range e.addItems(&at) {
		if it.label == d.label && !it.off {
			it.do()
			e.remember()
			e.redraw()
			return
		}
	}
}

func (e *studio) paintAddDrag(p painter) {
	d := e.addDrag()
	if d == nil || !d.moved {
		return
	}
	if vp := e.viewRect(p.size); d.at.In(vp) && !e.flat {
		if to, err := e.placeFor(&d.at, .5); err == nil {
			e.strokeBox(p, solidBox{mid: to, arms: [3]vec{{.5, 0, 0}, {0, .5, 0}, {0, 0, .5}}}, theme.Jade)
		}
	}
	w := p.width(d.label, theme.Small, true) + 20
	x, y := max(4, min(d.at.X+14, p.size.X-w-4)), max(4, min(d.at.Y+12, p.size.Y-28))
	p.box(image.Rect(x, y, x+w, y+24), 4, theme.Raised, theme.Bevel)
	p.text(image.Rect(x+10, y, x+w-8, y+24), d.label, theme.Small, theme.Bright, true)
}

// Copied objects also go to the clipboard of the desktop as text, so that
// another Studio window can paste them.
const (
	clipHead = "trogon objects\n"
	maxClip  = 8 << 20
)

type clipText struct {
	Anchor    int             `json:"anchor"`
	Sun, Land bool            `json:",omitempty"`
	Roots     []clipTextRoot  `json:"roots"`
	Scene     json.RawMessage `json:"scene"`
}

type clipTextRoot struct {
	ID     uuid.UUID  `json:"id"`
	Parent uuid.UUID  `json:"parent"`
	Name   string     `json:"name"`
	Pos    [3]float32 `json:"position"`
	Turn   [4]float32 `json:"rotation"`
	Size   [3]float32 `json:"scale"`
	Lift   float32    `json:"lift"`
}

func (c *objectClip) encode(types *world.Types) (string, error) {
	// MarshalScene sorts what it is given.
	entities := make([]world.SceneEntity, len(c.entities))
	for i, en := range c.entities {
		parts := slices.Clone(en.Components)
		for j := range parts {
			parts[j].Fields = slices.Clone(parts[j].Fields)
		}
		entities[i] = world.SceneEntity{ID: en.ID, Components: parts}
	}
	data, err := world.MarshalScene(&world.Scene{Entities: entities}, types)
	if err != nil {
		return "", err
	}
	t := clipText{Anchor: c.anchor, Sun: c.sun, Land: c.land, Scene: data}
	for _, r := range c.roots {
		q := r.pose.Rotation
		t.Roots = append(t.Roots, clipTextRoot{r.id, r.parent, r.name, r.pose.Position, [4]float32{q.V[0], q.V[1], q.V[2], q.W}, r.pose.Scale, r.lift})
	}
	out, err := json.Marshal(t)
	if err == nil && len(out) > maxClip {
		err = errors.New("too much for the clipboard")
	}
	return clipHead + string(out), err
}

// decodeClip reads what another window copied. It may be anything.
func decodeClip(text string, types *world.Types) (*objectClip, error) {
	bad := errors.New("the clipboard holds no objects that this Studio can read")
	body, ok := strings.CutPrefix(text, clipHead)
	if !ok || len(body) > maxClip {
		return nil, bad
	}
	var t clipText
	if json.Unmarshal([]byte(body), &t) != nil || len(t.Roots) == 0 || t.Anchor < 0 || t.Anchor >= len(t.Roots) {
		return nil, bad
	}
	sc, err := world.ParseScene(t.Scene, types, nil)
	if err != nil {
		return nil, bad
	}
	c := &objectClip{entities: sc.Entities, anchor: t.Anchor, sun: t.Sun, land: t.Land}
	for _, r := range t.Roots {
		if !slices.ContainsFunc(sc.Entities, func(en world.SceneEntity) bool { return en.ID == r.ID }) || slices.ContainsFunc(c.roots, func(o clipRoot) bool { return o.id == r.ID }) {
			return nil, bad
		}
		if _, err := core.NewText(r.Name); err != nil {
			return nil, bad
		}
		pose := world.IdentityGlobal()
		pose.Position, pose.Scale = r.Pos, r.Size
		pose.Rotation.V, pose.Rotation.W = vec{r.Turn[0], r.Turn[1], r.Turn[2]}, r.Turn[3]
		for _, v := range []float32{r.Pos[0], r.Pos[1], r.Pos[2], r.Lift} {
			if !(v > -1e7 && v < 1e7) {
				return nil, bad
			}
		}
		c.roots = append(c.roots, clipRoot{r.ID, r.Parent, r.Name, pose, r.Lift})
	}
	return c, nil
}

// desktopClip is the clipboard that all programs share.
type desktopClip interface {
	ClipboardRead() (string, error)
	ClipboardWrite(text string) error
}

// shareClip gives the copy to the desktop, and says where it can be pasted.
// This window can paste it even if that fails.
func (e *studio) shareClip(c *objectClip) string {
	if e.win == nil || e.putClip(e.win, c) {
		return "Ctrl+V pastes, also in another scene or window"
	}
	return "Ctrl+V pastes, but only in this window"
}

func (e *studio) putClip(d desktopClip, c *objectClip) bool {
	text, err := c.encode(e.store().Types())
	if err == nil {
		err = d.ClipboardWrite(text)
	}
	if err == nil {
		e.clipSeen = text
		return true
	}
	e.log.Warn("the copy stays in this window", "error", err)
	// What the desktop still has is older than this copy.
	if text, err = d.ClipboardRead(); err == nil {
		e.clipSeen = text
	}
	return false
}

// fetchClip takes what another window copied since.
func (e *studio) fetchClip(d desktopClip) {
	if text, err := d.ClipboardRead(); err == nil {
		e.takeClip(text)
	}
}

func (e *studio) takeClip(text string) {
	if !strings.HasPrefix(text, clipHead) || text == e.clipSeen {
		return
	}
	c, err := decodeClip(text, e.store().Types())
	if err != nil {
		e.log.Warn("paste", "error", err)
		return
	}
	e.clip, e.clipSeen = c, text
}
