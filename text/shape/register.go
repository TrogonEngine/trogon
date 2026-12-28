package shape

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/go-text/typesetting/font"
)

// Font selects the face a line is shaped in.
type Font struct {
	// Family is a family registered with [Fonts.Register], or "" for the
	// default family of the shaper's [Fonts]; without one, the embedded
	// faces. An unknown family also gets the embedded faces.
	Family string
	// Weight is the CSS weight, 1 to 1000. 0 means 400 (regular).
	// The embedded faces have 400 and 700: from 600 up text is bold.
	Weight int
	// Italic asks for an italic face. The family's upright face serves
	// when it has none; slants are not synthesized.
	Italic bool
}

func (f Font) weight() int {
	if f.Weight <= 0 {
		return 400
	}
	return min(f.Weight, 1000)
}

// Direction is the base direction of a paragraph.
type Direction uint8

const (
	// DirAuto takes the direction from the first strong character
	// ([BaseRTL]).
	DirAuto Direction = iota
	DirLTR
	DirRTL
)

func (d Direction) rtl(s string) bool {
	switch d {
	case DirLTR:
		return false
	case DirRTL:
		return true
	}
	return BaseRTL(s)
}

// ErrFont reports font data that cannot be registered: not a TrueType or
// OpenType font or collection, or one the renderer cannot read.
var ErrFont = errors.New("shape: bad font")

// maxFontFile is the largest file [Fonts.RegisterFS] reads.
const maxFontFile = 64 << 20

// Fonts is a set of font families that a game registers, for example from
// its assets at start-up. A [Shaper] tries the face of the requested
// family first and the embedded faces (and the system CJK and emoji fonts)
// for the characters that face lacks. Fonts is safe for concurrent use:
// shapers see a registration at their next layout.
type Fonts struct {
	mu       sync.RWMutex
	families map[string][]*fontEntry
	def      string
	gen      atomic.Uint64 // counts changes, so shapers drop their faces
}

// DefaultFonts serves every [Shaper] whose Fonts is nil, and [Layout].
var DefaultFonts = new(Fonts)

// fontEntry is one registered face: a single font, a collection's member
// cut out of it.
type fontEntry struct {
	font   *parsed
	weight int
	italic bool
	// A font with a weight axis serves the weights from lo to hi.
	variable bool
	lo, hi   int
}

// Register adds the fonts in data, a TrueType or OpenType font or
// collection (.ttf, .otf, .ttc, .otc), to family. Weight and style come
// from each font's own tables. A face with the weight and style of one
// already in the family replaces it, so an asset can be reloaded. The data
// is copied.
func (fs *Fonts) Register(family string, data []byte) error {
	return fs.register(family, data, nil)
}

// RegisterAs adds a single font to family with the given weight and style,
// whatever its own tables say. Weight 0 means 400. A collection is an
// error: register it with [Fonts.Register].
func (fs *Fonts) RegisterAs(family string, weight int, italic bool, data []byte) error {
	return fs.register(family, data, &Font{Weight: weight, Italic: italic})
}

// RegisterFS registers the font file name of fsys with [Fonts.Register],
// for fonts shipped as game assets.
func (fs *Fonts) RegisterFS(fsys fs.FS, family, name string) error {
	f, err := fsys.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxFontFile+1))
	if err != nil {
		return err
	}
	if len(data) > maxFontFile {
		return fmt.Errorf("%w: %s is larger than %d MiB", ErrFont, name, maxFontFile>>20)
	}
	return fs.register(family, data, nil)
}

func (fs *Fonts) register(family string, data []byte, as *Font) error {
	if family == "" {
		return fmt.Errorf("%w: no family name", ErrFont)
	}
	members, err := font.ParseTTC(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("%w: %s: %v", ErrFont, family, err)
	}
	if as != nil && len(members) != 1 {
		return fmt.Errorf("%w: %s: a collection of %d fonts; register it with Register", ErrFont, family, len(members))
	}
	var added []*fontEntry
	for n, m := range members {
		single, err := singleFont(data, n)
		if err != nil {
			return fmt.Errorf("%w: %s: %v", ErrFont, family, err)
		}
		if &single[0] == &data[0] {
			single = bytes.Clone(data) // not a collection
		}
		p, err := parseFont(single)
		if err != nil {
			return fmt.Errorf("%w: %s: %v", ErrFont, family, err)
		}
		e := &fontEntry{font: p}
		if as != nil {
			e.weight, e.italic = as.weight(), as.Italic
		} else {
			a := m.Describe().Aspect
			e.weight, e.italic = int(a.Weight), a.Style == font.StyleItalic
			if e.weight <= 0 {
				e.weight = 400
			}
		}
		for _, ax := range p.src.VariationAxes() {
			if ax.Tag == [4]byte{'w', 'g', 'h', 't'} && ax.Maximum > ax.Minimum {
				e.variable, e.lo, e.hi = true, int(ax.Minimum), int(ax.Maximum)
			}
		}
		added = append(added, e)
	}
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if fs.families == nil {
		fs.families = map[string][]*fontEntry{}
	}
	list := fs.families[family]
	for _, e := range added {
		list = slices.DeleteFunc(list, func(o *fontEntry) bool {
			return o.weight == e.weight && o.italic == e.italic && o.variable == e.variable
		})
		list = append(list, e)
	}
	fs.families[family] = list
	fs.gen.Add(1)
	return nil
}

// Remove drops a family. A default family that is removed is unset.
func (fs *Fonts) Remove(family string) {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	delete(fs.families, family)
	if fs.def == family {
		fs.def = ""
	}
	fs.gen.Add(1)
}

// SetDefault makes a registered family the one that text without a family
// uses, the UI's included: while it is set, [Shaper.NeedsShaping] is true
// for every string. "" goes back to the embedded faces.
func (fs *Fonts) SetDefault(family string) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if _, ok := fs.families[family]; family != "" && !ok {
		return fmt.Errorf("shape: font family %q is not registered", family)
	}
	fs.def = family
	fs.gen.Add(1)
	return nil
}

// Default returns the default family, or "".
func (fs *Fonts) Default() string {
	fs.mu.RLock()
	defer fs.mu.RUnlock()
	return fs.def
}

// Families returns the registered family names, sorted.
func (fs *Fonts) Families() []string {
	fs.mu.RLock()
	defer fs.mu.RUnlock()
	out := make([]string, 0, len(fs.families))
	for name := range fs.families {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

// match returns the face of family that best fits weight and style, and
// the weight to draw a variable face at: the style first, then the closest
// weight, the heavier of two equally close ones from 500 up (CSS Fonts 4
// §5.2, simplified). Of faces that draw the same weight, the one registered
// for the closest weight wins, and a static one before a variable one.
func (fs *Fonts) match(family string, weight int, italic bool) (best *fontEntry, at int) {
	fs.mu.RLock()
	defer fs.mu.RUnlock()
	// far is how badly a face of weight w fits.
	far := func(w int) int {
		cost := 2 * abs(w-weight)
		if w != weight && (w > weight) != (weight >= 500) {
			cost++ // the wrong side of the requested weight
		}
		return cost
	}
	bestCost, bestTie := math.MaxInt, 0
	for _, e := range fs.families[family] {
		w := e.weight
		if e.variable {
			w = min(max(weight, e.lo), e.hi)
		}
		cost, tie := far(w), 2*far(e.weight)
		if e.variable {
			tie++
		}
		if e.italic != italic {
			cost += 1 << 20
		}
		if cost < bestCost || cost == bestCost && tie < bestTie {
			best, at, bestCost, bestTie = e, w, cost, tie
		}
	}
	return best, at
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// fontState is a shaper's view of its [Fonts]: fallback chains built for
// fonts, guarded by Shaper.mu, and laid-out paragraphs.
type fontState struct {
	src    *Fonts
	gen    uint64
	chains map[Font]*family
	faces  map[faceKey]*face
	// found counts the discoveries of system CJK fonts, which lengthen the
	// embedded chain.
	found atomic.Uint64

	paras paraCache
}

type faceKey struct {
	e      *fontEntry
	weight int
}

func (sh *Shaper) fonts() *Fonts {
	if sh.Fonts != nil {
		return sh.Fonts
	}
	return DefaultFonts
}

// renew drops the lines and chains of older fonts. It alone reads the
// generation, once and before the layout: fonts registered during a layout
// are then new to the next one. Call it with sh.mu held.
func (sh *Shaper) renew() {
	st, fs := &sh.ext, sh.fonts()
	gen := fs.gen.Load()
	if st.src == fs && st.gen == gen {
		return
	}
	st.src, st.gen = fs, gen
	clear(st.chains)
	clear(st.faces)
	sh.lines.clear()
}

// chain returns the fallback chain for f: the registered face of its
// family, then the embedded faces of the nearest embedded weight. Call it
// with sh.mu held, after renew and the discovery of the system fonts.
func (sh *Shaper) chain(f Font) *family {
	base := sh.families[0]
	if f.weight() >= 600 {
		base = sh.families[1]
	}
	st := &sh.ext
	fs := sh.fonts()
	name := f.Family
	if name == "" {
		if name = fs.Default(); name == "" {
			return base
		}
	}
	key := Font{name, f.weight(), f.Italic}
	if c, ok := st.chains[key]; ok && len(c.faces) == len(base.faces)+1 && c.emoji == base.emoji {
		return c
	}
	e, at := fs.match(name, key.Weight, key.Italic)
	if e == nil {
		return base
	}
	fk := faceKey{e, at}
	fc := st.faces[fk]
	if fc == nil {
		fc = e.font.face(float32(at))
		if st.faces == nil {
			st.faces = map[faceKey]*face{}
			st.chains = map[Font]*family{}
		}
		st.faces[fk] = fc
	}
	c := &family{weight: base.weight, faces: append([]*face{fc}, base.faces...), emoji: base.emoji}
	st.chains[key] = c
	return c
}
