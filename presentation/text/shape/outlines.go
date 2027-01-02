package shape

import ggtext "github.com/trogonengine/canvas/text"

// WalkOutlines visits each visible glyph in visual order. Positions are
// measured from the left edge of the line and its baseline, with Y down.
// Outline points are relative to this position, in the same units as Width.
// Returning an error stops traversal immediately.
func (l *Line) WalkOutlines(visit func(x, y float64, segments []ggtext.OutlineSegment) error) error {
	extractor := ggtext.NewOutlineExtractor()
	for _, run := range l.runs {
		face := run.face
		for _, g := range run.glyphs {
			outline, err := extractor.ExtractOutlineHintedVar(face.Source().Parsed(), g.GID, face.Size(), ggtext.HintingNone, face.Variations())
			if err != nil {
				return err
			}
			if outline == nil || outline.IsEmpty() {
				continue
			}
			if err := visit(g.X, g.Y, outline.Segments); err != nil {
				return err
			}
		}
	}
	return nil
}
