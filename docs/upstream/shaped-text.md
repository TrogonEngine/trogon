# Shaped, bidirectional text in gogpu/ui (local carry)

This record describes the local implementation in god3 on 2026-12-12. See the [calendar](README.md) for filing status, owner approval and policy checks. This change builds on U8 ([gg#577](https://github.com/gogpu/gg/issues/577)) and [ui#286](https://github.com/gogpu/ui/issues/286), and overlaps U9.

## Problem

With gogpu/ui `v0.1.56-0.20261211114805-680fdff770e7` and gg v0.52.9:

- `internal/render.Canvas.DrawText` and `DrawStyledText` draw with `gg.Context.DrawString` in its default mode. That path maps one rune to one glyph from Inter and never calls a shaper. Arabic letters are drawn unjoined and left to right. Hebrew and Arabic glyphs are missing from Inter. Harakat and niqqud are not positioned. The [measurement probe](U8-measure.md#reproduction) isolates the difference between measured and shaped advances.
- `MeasureText` uses `MeasureString`, which sums per-rune advances (U8). For `السلام عليكم` in Noto Sans Arabic at 40 px it returns 285.88 px. go-text shapes 12 glyphs (one lam-alef ligature) with an advance of 212.97 px (`TestArabicShaping`).
- No paragraph direction or bidi reordering is applied (UAX #9), so right-to-left text cannot be right aligned or reordered around embedded numbers and Latin.
- `textfield` moves the caret one rune at a time, so a combining mark or ZWJ sequence takes several key presses. Its caret x comes from per-rune offsets. In `12 كتب 34` ui#286 found four stops at one x.

## What god3 carries

The paths below refer to the original god3 checkout. In the split repositories, see [text shaping](https://github.com/TrogonEngine/trogon/tree/main/presentation/text/shape), the [Core text contracts](https://github.com/TrogonEngine/trogon/blob/main/foundation/core/contracts/ui/text.go), the [editor widget](https://github.com/TrogonEngine/trogon/blob/main/authoring/editor/ui/shaped.go) and the [Waterworks field editor](https://github.com/TrogonEngine/waterworks/blob/main/cmd/editor/field_edit.go).

- `presentation/text/shape` lays out one line with go-text/typesetting v0.3.5. It applies UAX #9 levels and L2 run reordering, splits by script and face, shapes with HarfBuzz and uses the fallback chain Inter → Noto Sans Arabic → Noto Sans Hebrew. Marks stay with their base face. Glyphs are drawn through gg's `DrawShapedGlyphs` in vector mode. The package also returns grapheme-cluster caret stops (UAX #29), the caret x and the visual selection intervals.
- The caret rule is as follows. Within a direction run, the caret sits at the shared edge of two graphemes. When the direction changes, it uses the edge of the more deeply embedded run. This gives the ten offsets of `12 كتب 34` ten different x positions (`TestMixedDirection`, `TestShapedFieldCaret`). Selections that cross a direction change split into several intervals.
- `contracts/ui.TextShaper` and `TextLine` describe a shaper to the UI plugin, because no plugin may import another. Each game host or editor instance owns a `*shape.Shaper` and passes it through `ui.Host.Shaper` or `ui.Editor.Shaper`. Font caches and layout scratch buffers are private to that instance. Without a shaper, every string keeps the toolkit's widgets.
- `plugins/ui/shaped.go` contains a `widget.Widget`. It renders the line into an image, then composites it with `Canvas.DrawImage`. It uses Inter's line box for vertical centring, like `DrawText`. Arabic marks overflow into the row padding instead of being clipped (`TestShapedOverflow`). Only strings for which the installed shaper's `NeedsShaping` is true use this path. These contain RTL characters, bidi controls, combining marks or Indic scripts. All other text keeps the existing widgets, so their pixels are unchanged. The widget tests in `plugins/ui` use a fake shaper. The real-shaper layout is tested in `cmd/game` (`TestDocumentRTL`).
- The book reader (`plugins/ui/document.go`) and the inspector's value column (`plugins/ui/editor.go`, both focused and unfocused) use the widget. `cmd/editor/field_edit.go` moves and deletes by grapheme cluster. In an RTL field Left moves forward in logical order.

## Proposed upstream change

These are separate PRs, smallest first, each with tests:

1. gg: U8 as filed. `text.Measure` and `MeasureString` should use the installed shaper.
2. gg: a direction-aware shaper interface, or bidi in `text.Shape` itself. The shaper would return runs in visual order with their levels, and `DrawString` would use the shaped path when a shaper is installed. go-text's `shaping.Segmenter` already does the splitting.
3. ui: `Canvas.DrawText` and `MeasureText` should draw and measure through `text.Shape` instead of the default bitmap `DrawString`. The ui default fallback chain should include faces for scripts that Inter lacks, or the app should be able to register them (`FontRegistry` already exists).
4. ui: `textfield` should step the caret and delete by grapheme cluster. `CaretOffsets` should return per-grapheme stops with the level-aware rule above instead of per-rune prefix sums. The work extends [ui#287](https://github.com/gogpu/ui/pull/287). Right alignment for RTL paragraphs should be added to `TextAlign` as start and end.

The local package and its tests can serve as the reference. Its four fonts are in `presentation/text/fonts` under OFL 1.1.

## Not covered

- IME composition (U7a, U7b).
- Line wrapping (U9). The book uses one line per catalogue entry.
- Pointer hit testing inside a shaped field. A click selects the row and does not place the caret.
- Visual-order arrow movement through mixed-direction text. Arrows follow logical order, reversed in an RTL paragraph, as in Monaco. In mixed text the caret can jump visually at a run boundary.
- Mirroring whole panels for RTL locales. Only the text inside each box aligns to its paragraph direction.
- Other text: menus, HUD, hierarchy names and inspector labels. These still use the UI path.
