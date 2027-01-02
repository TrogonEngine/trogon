package primitives

import (
	"math"
	"slices"

	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// unknownStr is the string representation for unknown/unrecognized values.
const unknownStr = "Unknown"

// TextAlign is an alias for widget.TextAlign for backward compatibility.
type TextAlign = widget.TextAlign

// TextAlign constants mapped to widget.TextAlign values.
const (
	// TextAlignStart aligns text to the start edge (left in LTR, right in RTL).
	TextAlignStart = widget.TextAlignStart

	// TextAlignCenter centers text horizontally.
	TextAlignCenter = widget.TextAlignCenter

	// TextAlignEnd aligns text to the end edge (right in LTR, left in RTL).
	TextAlignEnd = widget.TextAlignEnd
)

// TextOverflow specifies how text behaves when it exceeds its container.
type TextOverflow uint8

// TextOverflow constants.
const (
	// TextOverflowClip clips overflowing text at the container boundary.
	TextOverflowClip TextOverflow = iota

	// TextOverflowEllipsis truncates overflowing text and appends "...".
	TextOverflowEllipsis
)

// textOverflowNames maps each TextOverflow to its human-readable name.
var textOverflowNames = [...]string{
	TextOverflowClip:     "Clip",
	TextOverflowEllipsis: "Ellipsis",
}

// String returns a human-readable name for the text overflow mode.
func (o TextOverflow) String() string {
	if int(o) < len(textOverflowNames) {
		return textOverflowNames[o]
	}
	return unknownStr
}

// ImageFit specifies how an image is sized relative to its container.
type ImageFit uint8

// ImageFit constants.
const (
	// ImageFitContain scales the image to fit entirely within the container
	// while preserving aspect ratio. The image may not fill the entire
	// container.
	ImageFitContain ImageFit = iota

	// ImageFitCover scales the image to completely cover the container while
	// preserving aspect ratio. Parts of the image may be clipped.
	ImageFitCover

	// ImageFitFill stretches the image to exactly fill the container,
	// ignoring aspect ratio.
	ImageFitFill

	// ImageFitNone displays the image at its natural size, centered within
	// the container. Overflow is clipped.
	ImageFitNone
)

// imageFitNames maps each ImageFit to its human-readable name.
var imageFitNames = [...]string{
	ImageFitContain: "Contain",
	ImageFitCover:   "Cover",
	ImageFitFill:    "Fill",
	ImageFitNone:    "None",
}

// String returns a human-readable name for the image fit mode.
func (f ImageFit) String() string {
	if int(f) < len(imageFitNames) {
		return imageFitNames[f]
	}
	return unknownStr
}

// Border describes the border of a widget.
type Border struct {
	// Width is the border thickness in logical pixels.
	Width float32
	// Color is the border color.
	Color widget.Color
}

// IsZero returns true if the border has no visible thickness.
func (b Border) IsZero() bool {
	return b.Width <= 0 || b.Color.IsTransparent()
}

// Shadow describes a box shadow with an integer elevation level (0-5).
//
// Level 0 means no shadow. Higher levels produce progressively larger and
// more diffuse shadows. The rendering of each level is determined by the
// current theme; the primitives package uses a simple constant lookup.
type Shadow struct {
	// Level is the elevation level from 0 (none) to maxShadowLevel.
	Level int
}

// maxShadowLevel is the maximum supported shadow elevation.
const maxShadowLevel = 5

// IsZero returns true if the shadow has no elevation.
func (s Shadow) IsZero() bool {
	return s.Level <= 0
}

// shadowLayer is one rounded rectangle of a shadow.
type shadowLayer struct {
	offsetY float32 // down, in logical pixels
	spread  float32 // how far it reaches past the box, or inside it if negative
	radius  float32 // of its corners
	alpha   float32 // its own opacity (0..1), over the layers before it
}

// cast is a blurred shadow. blur is twice the standard deviation, as in CSS
// and Flutter.
type cast struct{ offsetY, blur, alpha float64 }

// casts are the shadows of levels 1 to 5: a soft ambient one around the box
// and a key one below it, as from a light above.
var casts = [maxShadowLevel][2]cast{
	{{0, 2, .10}, {1, 4, .16}},
	{{0, 3, .10}, {2, 8, .20}},
	{{0, 4, .10}, {5, 16, .24}},
	{{0, 6, .10}, {9, 26, .28}},
	{{0, 8, .10}, {14, 38, .32}},
}

// shadowPresets are the layers of each level. Only their radius depends on
// the box.
var shadowPresets = func() (all [maxShadowLevel][]shadowLayer) {
	for i, pair := range casts {
		for _, c := range pair {
			all[i] = append(all[i], c.layers()...)
		}
	}
	return all
}()

// layers cuts the falloff of a blurred edge into steps of opacity. Each
// step becomes a rectangle whose edge lies where the falloff reaches it, so
// the rectangles together are as dark as the blur at every distance. Most
// steps are coarse enough to survive rounding to 8 bits on a dark surface.
// The first few, far out, are finer: there a light one would show an edge.
func (c cast) layers() []shadowLayer {
	const step = .012
	var out []shadowLayer
	sigma := c.blur / 2
	for at, size := 0.0, .003; at < c.alpha-1e-9; size = min(step, size+.0015) {
		next := min(c.alpha, at+size)
		if c.alpha-next < step/2 {
			next = c.alpha
		}
		// The blur reaches a share p of its opacity where the normal
		// distribution does.
		p := (at + next) / 2 / c.alpha
		out = append(out, shadowLayer{
			offsetY: float32(c.offsetY),
			spread:  float32(-sigma * math.Sqrt2 * math.Erfinv(2*p-1)),
			radius:  float32(sigma),
			alpha:   float32((next - at) / (1 - at)),
		})
		at = next
	}
	return out
}

// shadowLayers returns the layers of the shadow of a box with the given
// corner radius, each cast from the largest to the smallest. Levels past the
// last are the last, and level 0 has none.
func shadowLayers(level int, radius float32) []shadowLayer {
	if level <= 0 {
		return nil
	}
	out := slices.Clone(shadowPresets[min(level, maxShadowLevel)-1])
	for i := range out {
		// Blur rounds corners: sharp ones end up round by about 1.5 sigma.
		l := &out[i]
		soft := 1.5 * l.radius
		l.radius = max(0, float32(math.Sqrt(float64(radius*radius+soft*soft)))+l.spread)
	}
	return out
}

// Direction specifies the layout direction for child widgets within a container.
type Direction uint8

// Direction constants.
const (
	// DirectionVertical lays out children from top to bottom (default).
	DirectionVertical Direction = iota

	// DirectionHorizontal lays out children from left to right.
	DirectionHorizontal

	// DirectionCircle puts children around a circle, clockwise from the top.
	// See [BoxWidget.Arc].
	DirectionCircle
)

// directionNames maps each Direction to its human-readable name.
var directionNames = [...]string{
	DirectionVertical:   "Vertical",
	DirectionHorizontal: "Horizontal",
	DirectionCircle:     "Circle",
}

// String returns a human-readable name for the layout direction.
func (d Direction) String() string {
	if int(d) < len(directionNames) {
		return directionNames[d]
	}
	return unknownStr
}

// ImageSource provides the natural dimensions of an image.
//
// Concrete implementations are provided by the rendering backend. The
// primitives package only queries the image bounds for layout; actual
// pixel data is drawn by the backend-specific Canvas implementation.
type ImageSource interface {
	// Bounds returns the natural pixel dimensions of the image.
	Bounds() [2]float32
}
