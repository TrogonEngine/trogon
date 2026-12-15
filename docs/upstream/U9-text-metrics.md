# Text metrics and wrapping (U9, local carry)

TrogonEngine/ui branch `feat/u9-text-metrics` carries two commits on 588d65e. gogpu/ui `main` only counts runes instead of bytes in its estimates (9272113), which real metrics replace.

## Metrics (99987d0)

Labels, buttons, badges, menus, tooltips and the other text widgets measure with the font the canvas paints with, instead of 0.5 to 0.6 of the font size per character. Line height is the font's ascent, descent and line gap. `render.MeasureText(s, style)` works from `Layout`, without a canvas. U10 adds the context as its first argument. With a custom shaper only `text.Shape` advances count, which avoids [gg#577](U8-measure.md). Dialog actions were hit-tested at an estimated width; they now use the painted one.

## Wrapping (85499c4)

`TextWidget` documented wrapping and reserved height for it, but painted one overflowing line. It now breaks at newlines, then spaces, then between grapheme clusters. `MaxLines(1)`, rows with height for one line, and zero or unbounded width stay on one line. Tooltips wrap to `MaxWidth`. `render.WrapText(s, style, maxWidth)` exposes the breaks.

## Limits

With a custom shaper the direct `Canvas` still paints unshaped glyphs. [U10](U10-font-family.md) fixes that. Each wrapped line takes its own bidi base direction. There are no CJK or hyphen break rules.

## Tests

Patch coverage is 232 of 234 lines. The editor and Waterworks `cmd` tests pass unmodified against the integration branch.
