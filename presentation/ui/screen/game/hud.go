package game

import (
	"cmp"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"maps"
	"math"
	"slices"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// HUD is how the player has the HUD. The zero value is as the files have it.
// Save it as JSON with the other settings of the player.
type HUD struct {
	// Scale is how large everything is, from 0.5 to 2. 0 is 1.
	Scale float32 `json:"scale,omitempty"`
	// Opacity is from 0.1 to 1. 0 is 1.
	Opacity float32 `json:"opacity,omitempty"`
	// Parts are the arranged children of a Hud by id. Ids that no screen has
	// do nothing.
	Parts screen.Parts `json:"parts,omitempty"`
}

func (h HUD) scale() float32 {
	if h.Scale == 0 {
		return 1
	}
	return h.Scale
}

func (h HUD) opacity() float32 {
	if h.Opacity == 0 {
		return 1
	}
	return h.Opacity
}

// Validate returns what is wrong with it, such as in a save that somebody has
// changed.
func (h HUD) Validate() error {
	var errs []error
	if s := h.scale(); !(s >= .5 && s <= 2) {
		errs = append(errs, fmt.Errorf("game: the scale of the HUD is from 0.5 to 2, not %v", s))
	}
	if o := h.opacity(); !(o >= .1 && o <= 1) {
		errs = append(errs, fmt.Errorf("game: the opacity of the HUD is from 0.1 to 1, not %v", o))
	}
	for _, id := range slices.Sorted(maps.Keys(h.Parts)) {
		if err := h.Parts[id].Validate(); err != nil {
			errs = append(errs, fmt.Errorf("game: part %q of the HUD: %w", id, err))
		}
	}
	return errors.Join(errs...)
}

// HUD returns how the player has the HUD, to save it or to change it and give
// it to [UI.SetHUD]. Its Parts are never nil.
func (u *UI) HUD() HUD {
	h := u.hud
	h.Parts = screen.Parts{}
	maps.Copy(h.Parts, u.hud.Parts)
	return h
}

// SetHUD changes the HUD, such as from a save or an options menu. Screens
// that are shown change with the next [UI.Image]. If h is not valid, nothing
// changes. [UI.UndoHUD] does not go back further than this.
func (u *UI) SetHUD(h HUD) error {
	if err := h.Validate(); err != nil {
		return err
	}
	u.past, u.future, u.merge = nil, nil, ""
	u.show(h)
	return nil
}

// show makes h the HUD.
func (u *UI) show(h HUD) {
	h.Parts = maps.Clone(h.Parts)
	u.hud = h
	for _, l := range u.huds {
		u.fit(l)
	}
	u.publish()
	for _, s := range []struct {
		signal state.Signal[float64]
		now    float32
	}{{u.hudScale, h.scale()}, {u.hudOpacity, h.opacity()}} {
		if float32(s.signal.Get()) != s.now {
			s.signal.Set(float64(s.now))
		}
	}
}

// maxHistory is how many changes of the HUD can be undone.
const maxHistory = 100

// change makes a change that can be undone. Changes one after the other with
// the same name, unless it is "", are undone together.
func (u *UI) change(name string, do func(*HUD)) {
	before, after := u.HUD(), u.HUD()
	do(&after)
	if before.equal(after) {
		return
	}
	if name == "" || name != u.merge || len(u.past) == 0 {
		if len(u.past) == maxHistory {
			u.past = slices.Delete(u.past, 0, 1)
		}
		u.past = append(u.past, before)
	}
	u.future, u.merge = nil, name
	u.show(after)
}

func (h HUD) equal(x HUD) bool {
	return h.scale() == x.scale() && h.opacity() == x.opacity() && maps.Equal(h.Parts, x.Parts)
}

// UndoHUD takes back the last change that the player made to the HUD. It
// reports whether there was one. The action "hud.undo" does it too.
func (u *UI) UndoHUD() bool { return u.travel(&u.past, &u.future) }

// RedoHUD takes back a [UI.UndoHUD]. The action "hud.redo" does it too.
func (u *UI) RedoHUD() bool { return u.travel(&u.future, &u.past) }

func (u *UI) travel(from, to *[]HUD) bool {
	n := len(*from)
	if n == 0 {
		return false
	}
	h := (*from)[n-1]
	*from, *to, u.merge = (*from)[:n-1], append(*to, u.HUD()), ""
	u.show(h)
	return true
}

// ResetHUD shows the HUD as the files have it. The player can undo it. The
// action "hud.reset" does it too.
func (u *UI) ResetHUD() { u.change("", func(h *HUD) { *h = HUD{} }) }

// The layouts of this package.
const (
	top    = "top"
	bottom = "bottom"
	left   = "left"
	right  = "right"
	circle = "circle"
)

// Layouts returns the names for [UI.LayoutHUD]: those of this package, and
// those of [Options.Layouts].
func (u *UI) Layouts() []string {
	names := []string{top, bottom, left, right, circle}
	for _, name := range slices.Sorted(maps.Keys(u.o.Layouts)) {
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

// LayoutHUD arranges all parts at once, starting from the files:
//
//   - "top" and "bottom" move the parts of the other edge there
//   - "left" and "right" move all parts to that side
//   - "circle" makes a circle of everything that can be one
//
// What is in the center stays there, and sizes, colors and what is hidden stay
// as the player has them. A layout of [Options.Layouts] replaces everything.
// The player can undo it. The action "hud.layout.top" does the same, and so on.
func (u *UI) LayoutHUD(name string) error {
	if h, ok := u.o.Layouts[name]; ok {
		if err := h.Validate(); err != nil {
			return err
		}
		u.change("", func(now *HUD) { *now = h })
		return nil
	}
	if !slices.Contains(u.Layouts(), name) {
		return fmt.Errorf("game: there is no layout %q of the HUD", name)
	}
	anchors := screen.Anchors()
	u.change("", func(h *HUD) {
		for _, p := range u.all() {
			to := p.File
			i := slices.Index(anchors, to.Anchor)
			col, row := i%3, i/3
			switch {
			case name == circle || i == 4: // the center
			case name == top && row == 2:
				row = 0
			case name == bottom && row == 0:
				row = 2
			case name == left:
				col, to.X = 0, 0
			case name == right:
				col, to.X = 2, 0
			}
			now := h.Parts[p.ID]
			shape := now.Shape
			now.Anchor, now.X, now.Y, now.Shape = anchors[3*row+col], to.X, to.Y, ""
			if i == 4 {
				now.Shape = shape
			} else if name == circle && slices.Contains(p.Shapes, name) {
				now.Shape = name
			}
			h.Parts[p.ID] = now
		}
	})
	return nil
}

// faint is the opacity of hidden parts while the player arranges the HUD.
const faint = .3

// publish shows the parts as they are arranged. While the player does that,
// also those that the program has no use for now, and faintly the hidden ones.
func (u *UI) publish() {
	parts := maps.Clone(u.hud.Parts)
	if parts == nil {
		parts = screen.Parts{}
	}
	if u.edit != nil {
		for _, p := range u.all() {
			arranged := parts[p.ID]
			if arranged.Show == screen.ShowNever {
				arranged.Opacity = faint
			}
			arranged.Show = screen.ShowAlways
			parts[p.ID] = arranged
		}
	}
	u.parts.Set(parts)
	u.stale = true
}

// edit is what the player does with the HUD.
type edit struct {
	id   string // of the selected part
	held bool   // whether the pointer has it
	from geometry.Point
	off  geometry.Point // of the part from the pointer
	move bool           // whether it was dragged, and not only clicked
}

// editor takes the buttons that were pressed while the player arranges the
// HUD.
var editor = &layer{}

// part is a part of a HUD that is shown.
type part struct {
	screen.HudPart
	scale float32 // from its points to those of the other screens
}

// all returns the parts that the player can arrange.
func (u *UI) all() []*part {
	var all []*part
	for _, l := range u.huds {
		if v := l.screen.View(); v != nil {
			parts := v.Parts()
			for i := range parts {
				if parts[i].Hud != nil {
					all = append(all, &part{parts[i], u.hud.scale()})
				}
			}
		}
	}
	return all
}

// bounds returns where the part was last drawn.
func (p *part) bounds() geometry.Rect {
	w, ok := p.Widget.(interface{ ScreenBounds() geometry.Rect })
	if !ok {
		return geometry.Rect{}
	}
	return w.ScreenBounds()
}

// space returns where its Hud puts its parts.
func (p *part) space() geometry.Rect {
	r, pad := p.Hud.ScreenBounds(), p.Hud.Style().Padding
	return geometry.Rect{Min: r.Min.Add(geometry.Pt(pad.Left, pad.Top)), Max: r.Max.Sub(geometry.Pt(pad.Right, pad.Bottom))}
}

// EditHUD lets the player arrange the parts of the HUD until Back or Menu is
// pressed, or [UI.StopEditHUD] is called. The pointer drags a part, and the
// wheel changes its size. Next and Previous choose one, the directions move it
// along the edges, and Accept changes its shape. Larger, Smaller, Recolor, Hide,
// Undo and Redo do what they say. Parts that cover each other have a frame in the
// color error, and hidden ones are faint. Menus are out of sight and come back
// afterwards. The action "hud.edit" does this too.
//
// It reports whether there is something to arrange. All input belongs to it,
// so the game should be paused.
func (u *UI) EditHUD() bool {
	if u.edit != nil {
		return true
	}
	parts := u.all()
	if len(parts) == 0 {
		return false
	}
	u.leave()
	u.edit, u.merge = &edit{id: parts[0].ID}, ""
	u.publish()
	return true
}

// EditingHUD reports whether the player arranges the HUD.
func (u *UI) EditingHUD() bool { return u.edit != nil }

// StopEditHUD ends [UI.EditHUD]. [UI.HUD] has the result.
func (u *UI) StopEditHUD() {
	if u.edit != nil {
		u.edit, u.merge = nil, ""
		u.publish()
	}
}

// drawn returns the layers that show.
func (u *UI) drawn() func(func(*layer) bool) {
	if u.edit != nil {
		return slices.Values(u.huds)
	}
	return u.layers()
}

// selected returns the selected part and its position among all.
func (u *UI) selected() (parts []*part, at int) {
	parts = u.all()
	return parts, slices.IndexFunc(parts, func(p *part) bool { return p.ID == u.edit.id })
}

func (u *UI) editButton(b Button) {
	if b == Back || b == Menu {
		u.StopEditHUD()
		if b == Menu {
			u.CloseAll()
		}
		return
	}
	switch b {
	case Undo:
		u.UndoHUD()
		return
	case Redo:
		u.RedoHUD()
		return
	}
	parts, at := u.selected()
	if len(parts) == 0 {
		return
	}
	if at < 0 {
		u.edit.id, u.stale = parts[0].ID, true // the other one has gone
		return
	}
	p := parts[at]
	switch b {
	case Next, Previous:
		step := 1
		if b == Previous {
			step = len(parts) - 1
		}
		u.edit.id, u.stale = parts[(at+step)%len(parts)].ID, true
	case Accept:
		if len(p.Shapes) > 0 {
			now := u.hud.Parts[p.ID].Shape
			if !slices.Contains(p.Shapes, now) {
				now = p.File.Shape
			}
			next := p.Shapes[(slices.Index(p.Shapes, now)+1)%len(p.Shapes)]
			u.arrange("", p.ID, func(a *screen.Part) { a.Shape = next })
		}
	case Larger:
		u.grow(p.ID, 1)
	case Smaller:
		u.grow(p.ID, -1)
	case Recolor:
		if p.Colored {
			u.arrange("", p.ID, func(a *screen.Part) { a.Color = u.nextColor(a.Color) })
		}
	case Hide:
		u.arrange("", p.ID, func(a *screen.Part) {
			if a.Show == screen.ShowNever {
				a.Show = screen.ShowDefault
			} else {
				a.Show = screen.ShowNever
			}
		})
	case Up, Down, Left, Right:
		u.step(p, b)
	}
}

// step moves a part to the next anchor in a direction, without an offset.
func (u *UI) step(p *part, b Button) {
	now := u.hud.Parts[p.ID]
	if now.Anchor == "" {
		now = p.File
	}
	names := screen.Anchors()
	i := slices.Index(names, now.Anchor)
	x, y := i%3, i/3
	switch b {
	case Left:
		x = max(0, x-1)
	case Right:
		x = min(2, x+1)
	case Up:
		y = max(0, y-1)
	case Down:
		y = min(2, y+1)
	}
	u.arrange("", p.ID, func(a *screen.Part) { a.Anchor, a.X, a.Y = names[3*y+x], 0, 0 })
}

// arrange changes a part. name is that of [UI.change].
func (u *UI) arrange(name, id string, change func(*screen.Part)) {
	u.change(name, func(h *HUD) {
		p := h.Parts[id]
		change(&p)
		h.Parts[id] = p
	})
}

// standOut are colors that most color-blind people can tell apart too.
var standOut = []string{"#ffffff", "#f0e442", "#e69f00", "#d55e00", "#cc79a7", "#56b4e9", "#009e73"}

func (u *UI) nextColor(now string) string {
	colors := u.o.Colors
	if colors == nil {
		colors = standOut
	}
	i := slices.Index(colors, now) + 1 // 0 if it is the one of the file
	if i == len(colors) {
		return ""
	}
	return colors[i]
}

// grow makes a part larger or smaller by a tenth of its size in the file.
func (u *UI) grow(id string, steps float64) {
	u.arrange("grow "+id, id, func(a *screen.Part) {
		now := float64(cmp.Or(a.Scale, 1))
		a.Scale = float32(min(max(math.Round(now*10+steps)/10, .5), 2))
	})
}

// Distances in points: how far the pointer moves before it drags, and how
// close to an edge a part sticks to it.
const (
	dragAfter  = 4
	sticksFrom = 20
)

// grab takes the part under the pointer, or lets go of it.
func (u *UI) grab(down bool) {
	e := u.edit
	e.held, e.move = false, false
	if !down {
		return
	}
	for _, p := range slices.Backward(u.all()) {
		at := u.at.Scale(1 / p.scale)
		if r := p.bounds(); r.Contains(at) {
			e.id, e.held, e.from, e.off = p.ID, true, u.at, r.Min.Sub(at)
			u.stale, u.merge = true, ""
			return
		}
	}
}

// drag moves the part that the pointer has. It belongs to the anchor that
// its center is closest to, so it keeps its place in windows of other sizes.
func (u *UI) drag() {
	e := u.edit
	if !e.held || !e.move && e.from.Distance(u.at) < dragAfter {
		return
	}
	parts, i := u.selected()
	if i < 0 {
		e.held = false
		return
	}
	e.move = true
	p := parts[i]
	size, space := p.bounds().Size(), p.space()
	at := u.at.Scale(1 / p.scale).Add(e.off).Sub(space.Min)
	col, x := side(at.X, size.Width, space.Width())
	row, y := side(at.Y, size.Height, space.Height())
	name := screen.Anchors()[3*row+col]
	u.arrange("drag "+e.id, e.id, func(a *screen.Part) { a.Anchor, a.X, a.Y = name, x, y })
}

// side returns which third of the space the center of a part is in, and its
// offset from there. The part stays inside.
func side(at, size, space float32) (third int, offset float32) {
	free := max(0, space-size)
	at = min(max(at, 0), free)
	third = min(2, max(0, int(3*(at+size/2)/max(space, 1))))
	switch third {
	case 0:
		offset = at
	case 1:
		offset = at - free/2
	case 2:
		offset = free - at
	}
	if math.Abs(float64(offset)) < sticksFrom {
		offset = 0
	}
	return third, float32(math.Round(float64(offset)))
}

// outline draws lines around the parts that the player arranges.
func (u *UI) outline(img *image.RGBA) {
	k := float32(u.scale())
	const frameSpace = 4 // half of the usual gap, or less
	opaque := func(c widget.Color) color.NRGBA {
		return color.NRGBA{uint8(255 * c.R), uint8(255 * c.G), uint8(255 * c.B), 255}
	}
	parts := u.all()
	for _, p := range parts {
		r := p.bounds()
		if r.IsEmpty() {
			continue
		}
		r = r.Expand(frameSpace)
		c, wide := color.NRGBA{255, 255, 255, 110}, max(1, k)
		if p.ID == u.edit.id {
			c, wide = opaque(u.o.Look.Colors["primary"]), max(2, 3*k)
		}
		if slices.ContainsFunc(parts, func(x *part) bool { return x.ID != p.ID && u.covers(x, p) }) {
			c = opaque(u.o.Look.Colors["error"])
		}
		frame(img, r, k*p.scale, int(wide+.5), c)
	}
}

// covers reports whether two parts that are not hidden are in the same place.
func (u *UI) covers(a, b *part) bool {
	hidden := func(p *part) bool { return u.hud.Parts[p.ID].Show == screen.ShowNever }
	// Neighbors touch, and positions are rounded.
	x, y := a.bounds().Expand(-1), b.bounds().Expand(-1)
	return !hidden(a) && !hidden(b) && !x.IsEmpty() && !y.IsEmpty() && x.Intersects(y)
}

// frame draws a line around a rectangle.
func frame(img draw.Image, r geometry.Rect, scale float32, wide int, c color.Color) {
	px := func(v float32) int { return int(math.Round(float64(v * scale))) }
	in := image.Rect(px(r.Min.X), px(r.Min.Y), px(r.Max.X), px(r.Max.Y))
	out := in.Inset(-wide)
	for _, line := range []image.Rectangle{
		{out.Min, image.Pt(out.Max.X, in.Min.Y)}, {image.Pt(out.Min.X, in.Max.Y), out.Max},
		{image.Pt(out.Min.X, in.Min.Y), image.Pt(in.Min.X, in.Max.Y)}, {image.Pt(in.Max.X, in.Min.Y), image.Pt(out.Max.X, in.Max.Y)},
	} {
		draw.Draw(img, line, image.NewUniform(c), image.Point{}, draw.Over)
	}
}
