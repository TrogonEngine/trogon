// Package textfx paints text with effects: outlines, shadows, glows, bevels,
// gradients, patterns, letters that move, and any of them in any number and
// order.
//
// An effect does not see rectangles or blurred copies, as in CSS. It sees how
// far every pixel is from the edge of the letters, which way that edge lies,
// and which letter it belongs to. So an outline can stand away from the text,
// a gradient can follow the shape of a letter, and light can fall on it.
//
// Effects are plain values. A [Renderer] paints them on a [Text], on the CPU,
// into an image that every canvas can draw.
package textfx

import (
	"image"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Text is what effects are painted on: the coverage of its letters, in pixels
// of the display. Letters that stick out of the size by more than an eighth of
// its height may be cut. See [Reach]. So is what does not fit into a picture of
// 8192 pixels on each side and about 16 million in all: text as large as that
// is better drawn without effects.
type Text struct {
	Letters []Letter
	// Size is the size of the text in points, from its top left corner. A
	// point has Scale pixels.
	Size  geometry.Size
	Scale float32
	// Color fills the letters where no [Fill] does.
	Color widget.Color
	// Antialias is how smooth the edges are. With [High] the masks and
	// baselines of the letters are twice as fine as the display: they have two
	// pixels for each of its pixels, both ways. Scale and the picture that
	// [Renderer.Draw] returns are in those of the display all the same, and so
	// are the limits above.
	Antialias Antialias
}

// Antialias is how smooth edges are: those of the letters, and those that
// effects make, such as outlines, patterns and the folds of a [Bevel].
type Antialias uint8

// Kinds of antialiasing.
const (
	Normal Antialias = iota // every edge is smoothed on its own
	High                    // four samples for each pixel, which takes about four times as long
	// Off has hard pixels, as pixel art has: each is painted or not. Letters
	// move by whole pixels, and outlines, sides and patterns are as large as
	// whole ones, but at least one. What is blurred stays soft, and letters
	// that a [Reveal] fades stay transparent.
	Off
)

// Letter is one grapheme cluster, or the glyphs that can only be drawn
// together, such as a ligature or a word of a joined script.
type Letter struct {
	// Mask is the coverage. Its Rect is where it stands, in pixels from the
	// top left corner of the text. It must not change while a [Renderer]
	// paints it, and may be used again afterwards.
	Mask *image.Alpha
	// Baseline is where the letter stands on its line, in pixels: the middle
	// of its advance, and the baseline.
	Baseline geometry.Point
	Line     int
}

// Effect is one of the effects of this package. They paint in order, the
// first at the bottom. Sizes are in points and angles in degrees, clockwise
// from the direction to the right.
//
// Text without a [Fill] is filled with its own color. That fill stands before
// the first effect in the list that goes on a text, or at the end. These go
// behind a text: [Shadow] and [Glow] without Inner, [Outline] with an Offset
// of zero or more, [Extrude] and [Flame]. [Move], [Reveal] and [Rough] do not
// count, and all others go on it.
//
// An effect that goes behind a text but comes after a fill is only painted
// around the letters, and never covers them.
//
// Numbers that make no sense, such as a width that is not a number, count as
// zero, and no length is more than 400 points. Where 0 stands for a default, a
// number below it stands for none, but for the speed and the delay of a [Move].
// An effect whose Speed is 1 by default stands still with one below zero.
//
// What moves only depends on the time that [Renderer.Draw] gets, and on Seed. So
// any moment can be painted, and looks the same each time.
type Effect interface{ effect() }

// Kind is how a [Paint] lays out its colors.
type Kind uint8

// Kinds of paint. They reach over the ink of the text, or of a letter: from
// the first to the last pixel that its glyphs paint.
const (
	Linear  Kind = iota // along Angle, across the text
	Radial              // from the middle outwards to the corners, as wide and high as the text
	Sweep               // around the middle, from Angle, as wide and high as the text
	Contour             // from the edge of the letters to their core, or outwards for what is outside
)

// Paint is a color, or colors that run into each other.
type Paint struct {
	// Colors are spaced evenly unless Stops, from 0 to 1, says where each one
	// is. One color is a solid paint. None is the color of the text, unless the
	// effect says something else: a [Shadow] is black, and a [Shine] white.
	Colors []widget.Color
	Stops  []float32
	Kind   Kind
	Angle  float32
	// PerLetter lays the colors out for each letter instead of the text.
	PerLetter bool
	// Speed moves the colors, in runs per second. They then repeat, and the
	// last color runs into the first.
	Speed float32
}

// Solid returns a paint of one color.
func Solid(c widget.Color) Paint { return Paint{Colors: []widget.Color{c}} }

// Fill paints the inside of the letters.
type Fill struct{ Paint Paint }

// Outline paints a band around the letters, or inside them. Several with
// different offsets make several lines.
type Outline struct {
	Width float32
	// Offset is the distance from the edge of the letters to the inner side of
	// the band. Less than zero is inside: a band that touches the edge from
	// there has an Offset of -Width.
	Offset float32
	Soft   float32 // blur of both sides of the band, which makes it wider by as much
	Paint  Paint
}

// Shadow paints the shape of the letters behind them, or with Inner, the
// shadow that their edge casts on them.
type Shadow struct {
	X, Y   float32
	Blur   float32 // as in CSS: twice the standard deviation
	Spread float32 // makes the shape larger, with round corners
	Inner  bool
	Paint  Paint
}

// Glow paints light around the letters, or with Inner, in them. Light adds
// up: where it is strong the color turns to white, as in a photo of a lamp. A
// dark color gives little light. For a dark haze use a [Shadow].
type Glow struct {
	Size     float32 // how far it reaches
	Strength float32 // how bright it is. 0 is 1
	Heat     float32 // how much the light next to the letters turns white, from 0 to 1
	Inner    bool
	// Flicker and Pulse change the strength, from 0 for not at all to 1.
	// Pulse does it evenly, Speed times per second. 0 is once. Flicker goes
	// out now and then like a bad lamp, and faster with Speed too.
	Flicker, Pulse, Speed float32
	Paint                 Paint
}

// Bevel gives the letters a raised edge and lets light fall on it.
type Bevel struct {
	Depth     float32 // how far the edge reaches into the letters
	Round     float32 // from 0 for a straight chamfer to 1 for a round one
	Light     float32 // the direction that the light comes from
	Elevation float32 // of the light above the text. 0 is 45
	Shine     float32 // how strong and small the bright spots are, from 0 to 1
	Sunken    bool
	// Highlight and Shade are the colors of light and shadow. The default is
	// white and black.
	Highlight, Shade widget.Color
	// Soft rounds the folds where the edges meet, in points.
	Soft float32
	// Mirror is what polished letters reflect, as metal does: its colors run
	// from what is above the text to what is below it, whatever their Kind,
	// and each part of the edge shows those that it faces. Without colors
	// nothing is reflected.
	//
	// The flat front is a little round from the top of a line to its bottom. So
	// it shows the colors from about a quarter to three quarters of the way,
	// with the one halfway, the horizon, in the middle of the letters. The sky
	// is also a little towards the Light, so that the left and the right side
	// of a letter differ.
	//
	// The mirror covers the [Fill] and all else that is on the letters so far,
	// as much as its colors are opaque, and highlight and shade fall on it.
	// With Speed the colors run down the letters, as if the text turned.
	Mirror Paint
}

// Extrude gives the letters solid sides, as if they were cut out of a board.
type Extrude struct {
	Depth float32
	Angle float32 // the direction in which the sides go back
	// Spread makes the board larger than the letters, for an [Outline] as wide
	// to stand on it.
	Spread float32
	// Paint is the color of the sides. Several colors run from front to back,
	// whatever their Kind.
	Paint Paint
	// Shade darkens the sides that face away from the light, from 0 to 1. The
	// light is that of the first [Bevel], or else it comes from above.
	Shade float32
}

// Figure is the shape of a [Pattern].
type Figure uint8

// Figures of a pattern.
const (
	Stripes Figure = iota
	Dots
	Checks
	Noise // clouds
)

// Pattern paints a figure inside the letters.
type Pattern struct {
	Figure Figure
	Size   float32 // of one repetition. 0 is 8
	Amount float32 // how much of it is painted, from 0 to 1. 0 is a half
	Angle  float32
	Soft   float32 // blur of its edges
	Speed  float32 // how many repetitions it moves along Angle per second
	Paint  Paint
}

// Shine moves a band of light across the letters.
type Shine struct {
	Width float32 // 0 is the height of the text
	Angle float32 // of the band. 0 is upright
	// Every is the time from the start of one pass to the next. A pass takes a
	// second, or Every if that is less. Without it the band stands
	// still at At, from 0 at the left of the text to 1 at the right.
	Every time.Duration
	At    float32
	Paint Paint
}

// Motion is how letters move.
type Motion uint8

// Motions of letters.
const (
	Wave    Motion = iota // up and down, one after the other
	Shake                 // a little in every direction, each on its own
	Swing                 // around the baseline
	Bounce                // up from the baseline, as a ball
	Breathe               // larger and smaller
	Nod                   // the whole text tips forward and back, as a head
	Jitter                // fast and small, as if cold
	Ripple                // each letter grows as a wave runs through the text
	Grow                  // the text swells, trembles, and goes back
	Shrink                // the text shrinks away, and comes back
	Explode               // letters fly apart, and come back together
	Bloom                 // letters open one after the other, from small and bright
	Jelly                 // squashed and stretched
	Float                 // slowly, each on its own way, as in water
	Flip                  // around their upright middle, as cards
)

// Move moves every letter on its own, with all effects on it. It may stand
// anywhere in the list. [Nod], [Grow] and [Shrink] move the text as a whole.
type Move struct {
	Motion Motion
	// Size is how far, in points. It is in degrees for [Swing], [Nod] and
	// [Flip], where 360 is a whole turn, and in percent for [Breathe],
	// [Ripple], [Grow], [Shrink], [Bloom] and [Jelly].
	Size float32
	// Speed is in times per second. 0 is once, and below 0 the letters move
	// backwards.
	Speed float32
	// Delay is the time from one letter to the next, in parts of a turn. 0 is a
	// tenth. Below 0 the last letter is the first to move.
	Delay float32
	// Every is the time from the start of one play to the next, with a rest
	// between them. A play is one time of Speed for each letter, and is faster
	// if it would not fit. Without Every the motion goes on and on.
	Every time.Duration
}

// Entrance is how letters appear.
type Entrance uint8

// Entrances of letters.
const (
	Fade    Entrance = iota
	Rise             // from below
	Drop             // from above
	Zoom             // from a point
	Type             // at once, as from a typewriter
	Focus            // from a blur
	Spring           // from below, past its place, and back
	Turn             // around their upright middle, as cards
	Scatter          // from all over
	Swirl            // on a spiral
)

// Reveal shows the letters one after the other. It may stand anywhere in the
// list.
type Reveal struct {
	Entrance Entrance
	Amount   float32 // how much of the text shows, from 0 to 1
	Overlap  float32 // how many letters appear together with one, from 0. Type ignores it
}

// Dissolve eats holes into everything that is below it in the list.
type Dissolve struct {
	Amount float32 // how much is gone, from 0 to 1
	Size   float32 // of the holes. 0 is 12
	Edge   float32 // width of the burning edge
	Paint  Paint   // of the burning edge. A Contour runs across it, from the hole
	Seed   uint32
}

// Glitch tears everything that is below it in the list into strips, and
// its red, green and blue apart.
type Glitch struct {
	Size  float32 // how far
	Speed float32 // how often it changes per second. 0 stands still
	Seed  uint32
}

// Reflection mirrors everything that is below it in the list under the text,
// at the lowest pixel of its letters where they stand without [Move].
type Reflection struct {
	Height  float32 // how much of the text shows, from 0 to 1, until it has faded. 0 is a half
	Gap     float32
	Opacity float32 // next to the text. 0 is a half
}

// Trace draws the edge of the letters as a pen does, all the way around, and
// shows everything that is below it in the list only where the pen has been.
// Each letter fills when its line is done, and the line fades. At the end all is
// as without the effect.
type Trace struct {
	Amount float32 // how far the pen is, from 0 to 1
	Width  float32 // of the line. 0 is 2
	Paint  Paint   // of the line. A Contour runs along it, from the pen back
}

// Wipe paints over the letters from one side up to a place, as the words of a
// song that is sung, or a bar that fills. It is on the letters, as a [Fill] is:
// what follows it in the list, such as a [Bevel], is on top.
type Wipe struct {
	Amount float32 // how much is painted, from 0 to 1
	Angle  float32 // the direction in which it goes
	Soft   float32 // width of its front
	ByLine bool    // one line after the other instead of all at once
	Paint  Paint
}

// Liquid fills the letters with a liquid up to a level, which all of them share.
// It is on the letters, as a [Fill] is, and what is above the surface keeps the
// paint from before. The surface stays level while letters move. The default
// paint is water.
type Liquid struct {
	Level float32 // from 0 for empty to 1 for full, where it has no waves
	Wave  float32 // height of the waves. 0 is 3, less than 0 is calm
	Speed float32 // of the waves. 0 is 1
	Foam  float32 // width of the bright rim of the surface
	Paint Paint
}

// Grain is what [Particles] are.
type Grain uint8

// Grains of particles.
const (
	Sparkles Grain = iota // stars that light up and go out where they are
	Sparks                // fly up and cool down
	Snow                  // falls, and lies on the letters
	Confetti              // colored paper that turns as it falls
	Bubbles               // rise and burst
	Dust                  // hangs in the air
	Petals                // sail down
)

// Particles lets small things fly around the letters, or with Inner, in them.
// They are over everything below them in the list. To let them fly behind the
// letters, put them before a [Fill]. There are never more than 4000.
type Particles struct {
	Grain  Grain
	Amount float32 // how many there are, from 0 to 1. 0 is a half
	Size   float32 // of one. 0 is 3
	Reach  float32 // how far from the letters they come. 0 is 24
	Speed  float32 // 0 is 1
	Inner  bool
	Seed   uint32
	// Paint has the colors, of which each grain gets one. By default they are
	// those of the thing: warm white, fire, white, six bright colors, pale blue,
	// warm white, and pink.
	Paint Paint
}

// Veil hides everything that is below it in the list behind shimmering
// dust, such as invisible ink, until Amount is zero. The dust has the color of
// the text by default, and lies on the letters and close around them.
type Veil struct {
	Amount float32 // how much is hidden, from 0 to 1
	Size   float32 // of a grain. 0 is 1.5
	Speed  float32 // 0 is 1
	Seed   uint32
	Paint  Paint
}

// Flame lets fire burn up from the letters. It goes behind them. Its colors run
// from the letters to the tips, whatever the Kind of the Paint, and are those of
// a fire by default.
type Flame struct {
	Height float32 // 0 is 24
	Heat   float32 // how much of it is white, from 0 to 1
	Speed  float32 // 0 is 1
	Seed   uint32
	Paint  Paint
}

// Lightning lets sparks jump along and off the edge of the letters. They are
// over everything below them in the list, with light around them. Their core is
// white, and several colors run from there outwards, whatever the Kind of the
// Paint.
type Lightning struct {
	Reach  float32 // how far they jump. 0 is 16
	Width  float32 // 0 is 1.5. It is at most a third of Reach
	Amount float32 // how many there are, from 0 to 1. 0 is a half
	Speed  float32 // 0 is 1
	Seed   uint32
	Paint  Paint // the default is a cold blue
}

// Echo paints copies of everything that is below it in the list behind it, each
// further away and fainter, as the trail of something fast.
type Echo struct {
	Count int     // at most 16. 0 is 4
	X, Y  float32 // from one to the next
	Grow  float32 // how much larger each is, in percent
	Fade  float32 // how much fainter each is, from 0 to 1. 0 is 0.4
	Speed float32 // moves the copies outwards, in copies per second
	// Paint has their color: several run from the first copy to the last,
	// whatever its Kind. Without colors they keep their own.
	Paint Paint
}

// Rough makes edges uneven, as those of chalk, torn paper or a drawing that
// moves. It changes the shape of the letters for all effects, and may stand
// anywhere in the list.
type Rough struct {
	Size  float32 // how far the edge strays. 0 is 1.5
	Scale float32 // the length of one bump. 0 is 8
	Speed float32 // how often it is drawn anew per second. 0 is once for all
	Seed  uint32
}

// Pixelate turns everything that is below it in the list into squares, each as
// large as some whole pixels of the display.
type Pixelate struct {
	Size float32 // of a square. 0 is 6
	Hard bool    // squares are whole or not there, as in an old game
}

// Pixel is what a [Func] knows of a pixel.
type Pixel struct {
	// X and Y are in points from the top left corner of the text.
	X, Y float32
	// U and V are the place in the text, from 0 to 1.
	U, V float32
	// Distance to the edge of the letters in points, above zero inside.
	Distance float32
	// EdgeX and EdgeY point to where Distance grows, with the length 1.
	EdgeX, EdgeY float32
	// Letter is the index of the nearest letter.
	Letter int
	Time   float64 // in seconds
	// Below is what has been painted so far.
	Below widget.Color
}

// Func is an effect of your own: it returns the color to paint over a pixel.
// It is called from several goroutines.
type Func struct {
	// Reach is how far outside the letters it paints.
	Reach    float32
	Animated bool
	Color    func(p Pixel) widget.Color
}

func (Fill) effect()       {}
func (Outline) effect()    {}
func (Shadow) effect()     {}
func (Glow) effect()       {}
func (Bevel) effect()      {}
func (Extrude) effect()    {}
func (Pattern) effect()    {}
func (Shine) effect()      {}
func (Move) effect()       {}
func (Reveal) effect()     {}
func (Dissolve) effect()   {}
func (Glitch) effect()     {}
func (Reflection) effect() {}
func (Func) effect()       {}
func (Trace) effect()      {}
func (Wipe) effect()       {}
func (Liquid) effect()     {}
func (Particles) effect()  {}
func (Veil) effect()       {}
func (Flame) effect()      {}
func (Lightning) effect()  {}
func (Echo) effect()       {}
func (Rough) effect()      {}
func (Pixelate) effect()   {}
