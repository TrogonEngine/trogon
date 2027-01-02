// Package scene2d is a 2D scene drawn beside the 3D renderer: sprites and
// tile maps in world units, an orthographic camera that maps them to a
// view's pixels at an integer or fractional scale, draw order by layer,
// hit testing and a pointer that drags sprites.
//
// The scene draws through [Pass], an overlay after tone mapping, so it
// works alone (a view with nothing 3D in it) and over a 3D scene. Hit
// testing follows rotated, camera-relative bounds. Transparent pixels
// inside a textured sprite remain selectable.
//
// The input is the engine's: [Scene.Apply] takes [core.InputEvent] values,
// which a window delivers on screen and a test or a replay builds by hand.
// See [Sample] and cmd/scene2d for the sample that runs both ways.
package scene2d

import (
	"cmp"
	"image"
	"image/color"
	"math"
	"slices"

	"github.com/trogonengine/trogon/foundation/core"
)

// Rect is a rectangle in world units: its top-left corner and its size.
type Rect struct{ X, Y, W, H float32 }

// Sprite draws a rectangle or a posed mesh. Higher layers draw last.
// Within a layer the scene optionally sorts by feet, then by Raised and
// insertion order. A fixed sprite can be hit but never dragged.
type Sprite struct {
	Mesh     *SpriteMesh // optional weighted geometry
	Art      Art
	Parallax float32 // fraction of Scene.Scroll applied to this layer
	Name     string
	Rect     Rect
	Layer    int32
	Raised   uint32 // place in the layer, which a press sets, see [Scene.Apply]
	Color    color.NRGBA
	Fixed    bool

	// Light is how much of the colour takes the scene's [Lighting], from 0
	// (drawn as it is) to 1.
	Light float32
	// Height is how far the sprite's top stands out of the scene, in world
	// units. A sprite with a height casts shadows on lit sprites below it.
	Height float32
	// Bevel is the width of the rounded edge, in world units, and Shine how
	// strong the highlights are, from 0 to 1.
	Bevel, Shine float32
	// Glow is how strongly the sprite's own picture shines beyond its edges,
	// as a lamp, a spell or a neon sign: 0 is none and 1 to 4 are usual.
	// Sprites and tiles in front of it cover its glow, but not what reaches
	// over them. It lights nothing: add a light for that.
	Glow float32
}

// Camera maps world units to pixels: pixel = Offset + world * Scale.
type Camera struct {
	Scale            float32
	OffsetX, OffsetY float32
}

// Fit returns the camera that shows a w by h world centred in a view of
// width by height pixels, as large as fits. With integer set the scale is
// a whole number (at least 1), so every world unit is the same number of
// pixels.
func Fit(w, h float32, width, height uint32, integer bool) Camera {
	s := min(float32(width)/w, float32(height)/h)
	if integer {
		s = max(1, float32(math.Floor(float64(s))))
	}
	return Camera{Scale: s, OffsetX: (float32(width) - w*s) / 2, OffsetY: (float32(height) - h*s) / 2}
}

// Pixels returns the pixels r covers. Edges are rounded to the nearest
// pixel boundary, so at any scale sprites that touch in the world touch on
// screen, and a pixel belongs to a sprite exactly when its centre is
// inside the drawn rectangle.
func (c Camera) Pixels(r Rect) image.Rectangle {
	return image.Rect(c.snap(c.OffsetX+r.X*c.Scale), c.snap(c.OffsetY+r.Y*c.Scale),
		c.snap(c.OffsetX+(r.X+r.W)*c.Scale), c.snap(c.OffsetY+(r.Y+r.H)*c.Scale))
}

func (Camera) snap(v float32) int { return int(math.Floor(float64(v) + 0.5)) }

// Scene is a list of sprites and tile maps seen through a camera, and the
// pointer's drag.
type Scene struct {
	// SortY orders sprites and diamond or hex tile rows by their visible feet within each layer.
	SortY         bool
	Scroll        [2]float32
	Grade         Grade
	Width, Height float32 // the world's size, which Fit shows
	Sprites       []Sprite
	TileMaps      []TileMap // drawn by [Pass.Show]
	Camera        Camera

	order          []int
	px, py         float32 // pointer, in pixels
	held           int     // sprite being dragged plus one; 0 for none
	heldName       string
	grabX, grabY   float32 // pointer at the press
	startX, startY float32 // sprite at the press
}

// Fit sets the camera to show the world in a view of width by height.
func (s *Scene) Fit(width, height uint32, integer bool) {
	s.Camera = Fit(s.Width, s.Height, width, height, integer)
}

// Order returns the sprites' indices in drawing order, back to front.
func (s *Scene) Order() []int {
	s.order = s.order[:0]
	for i := range s.Sprites {
		s.order = append(s.order, i)
	}
	slices.SortStableFunc(s.order, func(a, b int) int {
		p, q := &s.Sprites[a], &s.Sprites[b]
		if p.Layer != q.Layer {
			return cmp.Compare(p.Layer, q.Layer)
		}
		if s.SortY {
			a, b := s.camera(p).Pixels(p.Rect).Max.Y, s.camera(q).Pixels(q.Rect).Max.Y
			if a != b {
				return cmp.Compare(a, b)
			}
		}
		return cmp.Compare(p.Raised, q.Raised)
	})
	return s.order
}

// Quads appends the sprites' quads to dst, in drawing order.
func (s *Scene) Quads(dst []Quad) []Quad {
	for _, i := range s.Order() {
		sp := &s.Sprites[i]
		if r := s.camera(sp).Pixels(sp.Rect); !r.Empty() {
			q := Quad{Art: sp.Art, Rect: r, Color: sp.Color, Layer: sp.Layer, Light: sp.Light,
				Height: sp.Height * s.Camera.Scale, Bevel: sp.Bevel * s.Camera.Scale, Shine: sp.Shine, Glow: sp.Glow}
			if sp.Mesh == nil {
				dst = append(dst, q)
			} else {
				for _, t := range sp.Mesh.triangles {
					q.triangle = sp.triangle(t, s.camera(sp))
					q.skinned = true
					dst = append(dst, q)
				}
			}
		}
	}
	return dst
}

// Hit returns the topmost sprite drawn on the pixel under (x, y), in
// pixels, or -1.
func (s *Scene) Hit(x, y float32) int {
	p := image.Pt(int(math.Floor(float64(x))), int(math.Floor(float64(y))))
	order := s.Order()
	for k := len(order) - 1; k >= 0; k-- {
		i := order[k]
		sp := &s.Sprites[i]
		r := s.camera(sp).Pixels(sp.Rect)
		if sp.Mesh != nil {
			if sp.contains(s.camera(sp), p) {
				return i
			}
			continue
		}
		if sp.Art.Angle != 0 {
			sn, cs := math.Sincos(-float64(sp.Art.Angle))
			cx, cy := float64(r.Min.X+r.Max.X)/2, float64(r.Min.Y+r.Max.Y)/2
			dx, dy := float64(p.X)+.5-cx, float64(p.Y)+.5-cy
			if image.Pt(int(math.Floor(cx+dx*cs-dy*sn)), int(math.Floor(cy+dx*sn+dy*cs))).In(r) {
				return i
			}
			continue
		}
		if p.In(r) {
			return i
		}
	}
	return -1
}

// Dragging returns the sprite being dragged, or -1. When Sprites changes during
// a drag, the drag follows the sprite's Name, and ends if no movable sprite has
// it. Sprites that share a name, or have none, are told apart only by their
// index: say with [Scene.SetDragging] where the sprite is now.
func (s *Scene) Dragging() int {
	i := s.held - 1
	if i < 0 || i < len(s.Sprites) && s.Sprites[i].Name == s.heldName && !s.Sprites[i].Fixed {
		return i
	}
	i = -1
	if s.heldName != "" {
		i = slices.IndexFunc(s.Sprites, func(sp Sprite) bool { return sp.Name == s.heldName && !sp.Fixed })
	}
	s.held = i + 1
	return i
}

// SetDragging says which index the dragged sprite has after a change of
// Sprites. -1 ends the drag. Only a press begins one.
func (s *Scene) SetDragging(i int) {
	if s.held == 0 || i < 0 || i >= len(s.Sprites) {
		s.held = 0
		return
	}
	s.held, s.heldName = i+1, s.Sprites[i].Name
}

// Apply takes one input event. The pointer's position is in the view's
// pixels (window events are). A press of the primary mouse button picks
// the topmost sprite under the pointer and raises it above the others that
// can move: to the highest layer of those, so fixed sprites on layers over it
// stay on top. Moving the pointer drags it until the button is released.
func (s *Scene) Apply(ev core.InputEvent) {
	switch {
	case ev.Kind == core.InputPointer:
		s.px, s.py = ev.X, ev.Y
		if i := s.Dragging(); i >= 0 && s.Camera.Scale > 0 {
			r := &s.Sprites[i].Rect
			r.X = s.startX + (s.px-s.grabX)/s.Camera.Scale
			r.Y = s.startY + (s.py-s.grabY)/s.Camera.Scale
		}
	case ev.Kind == core.InputPress && ev.Device == core.DeviceMouse && ev.Code == 0:
		i := s.Hit(s.px, s.py)
		if i < 0 || s.Sprites[i].Fixed {
			return
		}
		order := s.Order()
		for k := len(order) - 1; order[k] != i; k-- {
			if top := &s.Sprites[order[k]]; !top.Fixed {
				s.Sprites[i].Layer, s.Sprites[i].Raised = top.Layer, top.Raised+1
				break
			}
		}
		s.held, s.heldName, s.grabX, s.grabY = i+1, s.Sprites[i].Name, s.px, s.py
		s.startX, s.startY = s.Sprites[i].Rect.X, s.Sprites[i].Rect.Y
	case ev.Kind == core.InputRelease && ev.Device == core.DeviceMouse && ev.Code == 0,
		ev.Kind == core.InputFocus && ev.X == 0, ev.Kind == core.InputReset:
		s.held = 0
	}
}
