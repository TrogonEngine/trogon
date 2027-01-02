package render

import (
	"bytes"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/trogonengine/canvas/text"
	"github.com/trogonengine/trogon/presentation/text/fonts"
	"github.com/trogonengine/trogon/presentation/ui/theme/font"
)

// defaultFontFamily is the embedded default font family name.
// Inter is pre-registered in every [FontRegistry] and used as fallback.
const defaultFontFamily = "Inter"

// FontRegistry manages font families and creates cached [text.FontSource]
// instances for rendering. It bridges [font.Registry] (metadata + CSS weight
// matching) with gg's [text.FontSource] (rendering).
//
// FontRegistry is safe for concurrent use.
//
// Resolution chain:
//  1. Exact match: family + weight + style
//  2. CSS weight matching via [font.Registry.Resolve]
//  3. Fallback to embedded Inter (Regular or Bold)
//
// Requests that resolve to the same face share one FontSource, so a font is
// parsed and its glyphs are cached once.
type FontRegistry struct {
	mu sync.RWMutex

	// metadata holds font family metadata and CSS weight matching logic.
	metadata *font.Registry

	// sources caches *text.FontSource by a composite key of
	// (family, weight, style) that was requested.
	sources map[sourceKey]*text.FontSource

	// parsed holds the FontSource of each registered face, by the address of
	// its data in metadata.
	parsed map[*byte]*text.FontSource
}

// sourceKey identifies a resolved font source in the cache.
type sourceKey struct {
	family string
	weight font.Weight
	style  font.Style
}

// NewFontRegistry creates a new FontRegistry with embedded Inter as the
// default font family.
func NewFontRegistry() *FontRegistry {
	r := &FontRegistry{
		metadata: font.NewRegistry(),
		sources:  make(map[sourceKey]*text.FontSource),
		parsed:   make(map[*byte]*text.FontSource),
	}

	// Pre-register embedded Inter font as the default family so that
	// unset FontFamily fields resolve to Inter.
	r.metadata.RegisterFamily(font.Family{
		Name: defaultFontFamily,
		Faces: []font.Face{
			{Weight: font.Regular, Style: font.Normal, Data: fonts.InterRegular},
			{Weight: font.Bold, Style: font.Normal, Data: fonts.InterBold},
		},
	})

	return r
}

// Register adds a font face to the registry, or replaces the one with the same
// family, weight and style. Requests resolved before now see the new face.
//
// The data parameter must contain valid TTF or OTF font data, which is copied.
//
// Returns an error if the font data cannot be parsed into a [text.FontSource].
func (r *FontRegistry) Register(family string, weight font.Weight, style font.Style, data []byte) error {
	if len(data) == 0 {
		return fmt.Errorf("fontregistry: empty font data for %s/%s/%s", family, weight, style)
	}

	// Validate that the font data can be parsed before storing.
	src, err := text.NewFontSource(data)
	if err != nil {
		return fmt.Errorf("fontregistry: invalid font data for %s/%s/%s: %w", family, weight, style, err)
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	data = bytes.Clone(data)
	r.metadata.RegisterFamily(font.Family{
		Name: family,
		Faces: []font.Face{
			{Weight: weight, Style: style, Data: data},
		},
	})
	r.parsed[&data[0]] = src

	// A request that settled for another weight, or for the default family,
	// may match the new face better.
	clear(r.sources)
	fontRegistrations.Add(1)

	return nil
}

// Resolve finds the best matching [text.FontSource] for the given family,
// weight, and style. Returns nil if no font can be resolved (should not
// happen in practice because Inter is always registered).
//
// Resolution uses CSS font-matching via [font.Registry.Resolve], then
// creates and caches a [text.FontSource] from the resolved data.
func (r *FontRegistry) Resolve(family string, weight font.Weight, style font.Style) *text.FontSource {
	key := sourceKey{family: family, weight: weight, style: style}
	r.mu.RLock()
	src, ok := r.sources[key]
	r.mu.RUnlock()
	if ok {
		return src
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	// Resolve font data via CSS weight matching.
	data, ok := r.metadata.Resolve(family, weight, style)
	if !ok {
		// Fall back to default family (Inter).
		data, ok = r.metadata.Resolve(defaultFontFamily, weight, style)
	}
	if !ok || len(data) == 0 {
		return nil
	}

	src, ok = r.parsed[&data[0]]
	if !ok {
		var err error
		if src, err = text.NewFontSource(data); err != nil {
			return nil
		}
		r.parsed[&data[0]] = src
	}
	r.sources[key] = src
	return src
}

// HasFamily reports whether the given family name is registered.
func (r *FontRegistry) HasFamily(family string) bool {
	return r.metadata.HasFamily(family)
}

// FamilyNames returns a sorted list of all registered family names.
func (r *FontRegistry) FamilyNames() []string {
	return r.metadata.FamilyNames()
}

// fontRegistrations counts the fonts registered in any registry, so that what
// was measured with the fonts before can be dropped.
var fontRegistrations atomic.Uint64

// globalFontRegistry is the process-wide font registry singleton.
// Initialized lazily via [GlobalFontRegistry].
var (
	globalRegistryOnce sync.Once
	globalRegistry     *FontRegistry
)

// GlobalFontRegistry returns the process-wide [FontRegistry] singleton.
//
// The global registry is created lazily on first call with embedded Inter
// pre-registered. Plugin font loading and Canvas rendering both use this
// singleton to share font data.
func GlobalFontRegistry() *FontRegistry {
	globalRegistryOnce.Do(func() {
		globalRegistry = NewFontRegistry()
	})
	return globalRegistry
}
