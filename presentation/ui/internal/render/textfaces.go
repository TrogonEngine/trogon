package render

import (
	"math"
	"slices"
	"unicode"

	"github.com/trogonengine/canvas/text"
	"github.com/trogonengine/trogon/presentation/ui/theme/font"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// textFaces are the fonts one text style is painted with. Measuring, painting
// and caret placement all split text with [textFaces.runs], so they agree on
// the face of every glyph.
//
// Text is split into runs of a single font here rather than through a
// text.MultiFace because a recorded scene holds one font per run, and because
// gg's CPU text path ignores the device scale for composite faces.
type textFaces struct {
	face text.Face // nil when no font could be loaded

	// The fallback families are resolved only for text that needs them.
	size     float64
	weight   font.Weight
	slant    font.Style
	fallback []string

	dir widget.ReadingDirection // of a paragraph, for text that needs bidi
}

// textRun is a stretch of text painted in a single face.
type textRun struct {
	face text.Face
	text string
}

// resolveTextFaces returns the faces for a style. A style without a family uses
// the family in fonts. If neither names one, or the one named is not
// registered, the text is painted with the embedded font.
func resolveTextFaces(style widget.TextStyle, fonts widget.TextFonts) textFaces {
	f := textFaces{
		size:     float64(style.FontSize),
		weight:   font.Regular,
		slant:    font.Normal,
		fallback: fonts.Fallback,
		dir:      style.Direction,
	}
	switch {
	case style.Weight > 0:
		f.weight = font.Weight(min(style.Weight, 1000))
	case style.Bold:
		f.weight = font.Bold
	}
	if style.Italic {
		f.slant = font.Italic
	}

	family := style.FontFamily
	if family == "" {
		family = fonts.Family
	}
	if family == "" {
		if !style.Italic && (f.weight == font.Regular || f.weight == font.Bold) {
			f.face = defaultFace(style.FontSize, f.weight == font.Bold)
			return f
		}
		family = defaultFontFamily
	}
	if source := GlobalFontRegistry().Resolve(family, f.weight, f.slant); source != nil {
		f.face = source.Face(f.size)
	}
	return f
}

// fallbackFaces returns the faces of the registered fallback families.
func (f textFaces) fallbackFaces() []text.Face {
	registry := GlobalFontRegistry()
	faces := make([]text.Face, 0, len(f.fallback))
	for _, family := range f.fallback {
		if !registry.HasFamily(family) {
			continue
		}
		if source := registry.Resolve(family, f.weight, f.slant); source != nil {
			faces = append(faces, source.Face(f.size))
		}
	}
	return faces
}

// runs splits s into runs that are each painted in one face.
//
// A grapheme cluster takes the first face, starting with the style's own, that
// has all of its characters, or else the first that has its base character. One
// that no face has stays with the style's own face, which paints it as a
// missing glyph.
//
// Spaces between two words of the same fallback face stay with that face, and
// between right-to-left words digits and punctuation do too. Taking them from
// the style's own face would cut the phrase into runs that a shaper cannot
// order, because each is shaped on its own.
func (f textFaces) runs(s string) []textRun {
	runes := []rune(s)
	if len(f.fallback) == 0 || hasGlyphs(f.face, runes) {
		return []textRun{{f.face, s}}
	}
	fallback := f.fallbackFaces()
	if len(fallback) == 0 {
		return []textRun{{f.face, s}}
	}
	faces := append([]text.Face{f.face}, fallback...)

	var clusters []faceCluster
	for start := 0; start < len(runes); {
		end := start + 1
		for !isGraphemeBoundary(runes, end) {
			end++
		}
		c := faceCluster{runes: runes[start:end]}
		if slices.ContainsFunc(c.runes, needsGlyph) {
			c.face = pickFace(faces, c.runes)
		} else if len(clusters) > 0 {
			c.face = clusters[len(clusters)-1].face
		}
		clusters = append(clusters, c)
		start = end
	}
	joinNeutrals(faces, clusters)

	var out []textRun
	for start := 0; start < len(clusters); {
		end, length := start, 0
		for end < len(clusters) && clusters[end].face == clusters[start].face {
			length += len(clusters[end].runes)
			end++
		}
		out = append(out, textRun{faces[clusters[start].face], string(runes[:length])})
		runes = runes[length:]
		start = end
	}
	return out
}

// faceCluster is a grapheme cluster and the index of its face.
type faceCluster struct {
	runes []rune
	face  int
}

func (c faceCluster) isLetter() bool { return unicode.IsLetter(c.runes[0]) }

// pickFace returns the index of the face that paints a grapheme cluster.
func pickFace(faces []text.Face, cluster []rune) int {
	has := func(runes []rune) func(text.Face) bool {
		return func(face text.Face) bool { return hasGlyphs(face, runes) }
	}
	if i := slices.IndexFunc(faces, has(cluster)); i >= 0 {
		return i
	}
	base := slices.IndexFunc(cluster, needsGlyph)
	return max(0, slices.IndexFunc(faces, has(cluster[base:base+1])))
}

// joinNeutrals moves the characters between two words of the same fallback
// face into that face, under the conditions [textFaces.runs] describes.
func joinNeutrals(faces []text.Face, clusters []faceCluster) {
	for start := 1; start < len(clusters); start++ {
		if clusters[start].isLetter() || !clusters[start-1].isLetter() {
			continue
		}
		end := start
		for end < len(clusters) && !clusters[end].isLetter() {
			end++
		}
		if end == len(clusters) {
			return
		}
		before, after := clusters[start-1], clusters[end]
		if before.face != after.face || before.face == 0 {
			continue
		}
		rtl := isRightToLeft(before.runes[0]) && isRightToLeft(after.runes[0])
		join := true
		for _, c := range clusters[start:end] {
			if !rtl && !isBreakSpace(c.runes[0]) || !hasGlyphs(faces[before.face], c.runes) {
				join = false
				break
			}
		}
		if join {
			for i := start; i < end; i++ {
				clusters[i].face = before.face
			}
		}
	}
}

// hasGlyphs reports whether face has every character of runes that is painted
// at all.
func hasGlyphs(face text.Face, runes []rune) bool {
	for _, r := range runes {
		if needsGlyph(r) && !face.HasGlyph(r) {
			return false
		}
	}
	return true
}

// needsGlyph reports whether r is painted. Control and format characters, such
// as joiners and direction marks, only affect their neighbors, so a font
// without them still covers the text.
func needsGlyph(r rune) bool {
	if r < unicode.MaxLatin1 {
		return !unicode.IsControl(r) && r != '­' // soft hyphen
	}
	return !unicode.Is(unicode.Variation_Selector, r) &&
		(!unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Prepended_Concatenation_Mark, r))
}

// isRightToLeft reports whether r is a letter of a right-to-left script. The
// Unicode blocks set aside for those scripts are contiguous.
func isRightToLeft(r rune) bool {
	return r >= 0x0590 && r <= 0x08FF || // Hebrew, Arabic, Syriac, Thaana, N'Ko
		r >= 0xFB1D && r <= 0xFDFF || r >= 0xFE70 && r <= 0xFEFF || // presentation forms
		r >= 0x10800 && r <= 0x10FFF || r >= 0x1E800 && r <= 0x1EFFF
}

// shapedWidth returns the advance of the shaped run, which [SceneCanvas] records.
func (r textRun) shapedWidth() float64 { return text.MeasureText(r.text, r.face) }

// drawnWidth returns the advance [Canvas] paints the run with. gg's DrawString
// places each rune at its hinted advance and knows nothing of shaping, so
// Canvas uses it only while the built-in shaper is installed.
func (r textRun) drawnWidth() float64 {
	if customShaper() {
		return r.shapedWidth()
	}
	w, _ := text.Measure(r.text, r.face)
	return w
}

// customShaper reports whether the app replaced gg's built-in shaper. The
// shaper is process-wide.
func customShaper() bool {
	_, builtin := text.GetShaper().(*text.OwnShaper)
	return !builtin
}

// caretOffsets is [caretOffsets] for text that may span several faces.
//
// Text that is reordered for its directions has the advances of the runs it
// is shown in, summed in the order it is written, so the last offset is still
// the width of the line. [textFaces.runeBoxes] says where each rune went.
func (f textFaces) caretOffsets(s string) []float32 {
	if f.face == nil || s == "" {
		return caretOffsets(f.face, s, float32(f.size))
	}
	if needsBidi(s, f.dir) {
		boxes, _, _ := f.runeBoxes(s)
		offsets := make([]float32, len(boxes)+1)
		for i, b := range boxes {
			offsets[i+1] = offsets[i] + b.Right - b.Left
		}
		return offsets
	}
	runs := f.runs(s)
	offsets := caretOffsets(runs[0].face, runs[0].text, float32(f.size))
	for _, run := range runs[1:] {
		base := offsets[len(offsets)-1]
		for _, x := range caretOffsets(run.face, run.text, float32(f.size))[1:] {
			offsets = append(offsets, base+x)
		}
	}
	return offsets
}

// origin returns where text of the given width starts in a box: its left edge
// and baseline, on whole pixels so it is painted crisply. The line is centered
// vertically by the style's own face, so a fallback glyph does not move it.
func (f textFaces) origin(minX, minY, boxW, boxH, width float64, align widget.TextAlign) (x, baseline float64) {
	metrics := f.face.Metrics()
	baseline = math.Round(minY + (boxH-metrics.Ascent-metrics.Descent)/2 + metrics.Ascent)
	x = minX
	if width < boxW {
		x += (boxW - width) * align.Float64()
	}
	return math.Round(x), baseline
}
