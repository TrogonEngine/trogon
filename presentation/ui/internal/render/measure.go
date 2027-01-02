package render

import (
	"math"
	"sync"
	"unsafe"

	"github.com/trogonengine/canvas/text"
	"github.com/trogonengine/trogon/presentation/ui/theme/font"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// TextMeasurer measures text with the metrics of the font it is painted in.
//
// Widgets size themselves during Layout, where there is no canvas to ask. A
// TextMeasurer resolves the same face [Canvas] and [SceneCanvas] draw with, so
// a box sized from it holds the text that is painted into it later.
type TextMeasurer struct {
	textFaces
}

// NewTextMeasurer returns a measurer for text painted in the given style under
// ctx, whose theme chooses the family of a style that has none and the
// fallback families. See [widget.TextFontsOf]. Color and Align do not affect
// measurement.
func NewTextMeasurer(ctx widget.Context, style widget.TextStyle) TextMeasurer {
	return TextMeasurer{resolveTextFaces(style, widget.TextFontsOf(ctx))}
}

// TextWidth returns the width to reserve for s painted by
// [widget.Canvas.DrawText] under ctx at the given font size and weight.
func TextWidth(ctx widget.Context, s string, fontSize float32, bold bool) float32 {
	return NewTextMeasurer(ctx, widget.TextStyle{FontSize: fontSize, Bold: bold}).Width(s)
}

// Width returns the width to reserve for s on a single line.
//
// The two canvases space glyphs differently: [SceneCanvas] records the shaped
// run, with kerning, while [Canvas] draws each glyph at its hinted advance.
// Layout cannot know which one will paint, so the wider advance is used and
// the text fits either way. They differ by a few percent at most.
//
// When a custom shaper is installed both paint its glyphs, so only its advance
// counts. It may join or reorder letters, and text.Measure ignores it
// (gogpu/gg#577), so the sum of the per-rune advances says nothing about the
// text it produces.
func (m TextMeasurer) Width(s string) float32 {
	if s == "" {
		return 0
	}
	if m.face == nil {
		return float32(len([]rune(s))) * float32(m.size) * approxCharWidthRatio
	}
	key, cached := m.widthKey(s)
	if cached {
		if w, ok := widths.get(key); ok {
			return w
		}
	}
	runs, _ := m.lineRuns(s)
	w := float32(math.Max(shapedWidth(runs), drawnWidth(runs)))
	if cached {
		widths.put(key, w)
	}
	return w
}

// widthKey returns what the width of s depends on, and whether it may be
// kept: a custom shaper, a face without a source or a long text is measured
// every time.
func (m TextMeasurer) widthKey(s string) (widthKey, bool) {
	source := m.face.Source()
	if source == nil || len(s) > maxCachedWidthText || customShaper() {
		return widthKey{}, false
	}
	return widthKey{
		source: source, size: m.size, weight: m.weight, slant: m.slant,
		fallback: unsafe.SliceData(m.fallback), fallbacks: len(m.fallback),
		text: s,
	}, true
}

// widthKey identifies the width of a text in a face. The fallback families
// are those of a theme, which keeps its list, so the list is known by its
// address.
type widthKey struct {
	source    *text.FontSource
	size      float64
	weight    font.Weight
	slant     font.Style
	fallback  *string
	fallbacks int
	text      string
}

const (
	// maxCachedWidthText is the longest text whose width is kept, in bytes.
	maxCachedWidthText = 256
	// maxCachedWidths is how many widths are kept before they are dropped.
	maxCachedWidths = 4096
)

// widths keeps the widths of texts. Layout measures every text of a list
// again when one row changes, and shaping is most of that work.
var widths widthCache

// widthCache is a bounded map of widths, emptied when a font is registered,
// as fonts resolved before may now be others.
type widthCache struct {
	mu    sync.Mutex
	fonts uint64 // fontRegistrations when m was filled
	m     map[widthKey]float32
}

func (c *widthCache) get(k widthKey) (float32, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.fonts != fontRegistrations.Load() {
		return 0, false
	}
	w, ok := c.m[k]
	return w, ok
}

func (c *widthCache) put(k widthKey, w float32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if fonts := fontRegistrations.Load(); c.m == nil || len(c.m) >= maxCachedWidths || c.fonts != fonts {
		c.m, c.fonts = make(map[widthKey]float32), fonts
	}
	c.m[k] = w
}

// LineHeight returns the font's natural line box: ascent, descent and line
// gap, rounded to a whole pixel because the canvases snap text to the pixel
// grid and a fractional pitch would space the lines unevenly. It is that of the
// style's own font even where a fallback font paints some of the text.
func (m TextMeasurer) LineHeight() float32 {
	if m.face == nil {
		return float32(m.size) * approxLineHeightRatio
	}
	return float32(math.Round(m.face.Metrics().LineHeight()))
}

// approxLineHeightRatio is the line height, as a fraction of the font size,
// used when no font face is available.
const approxLineHeightRatio = 1.2
