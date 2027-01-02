# Translate and lay out text

Translate messages and lay out text in any direction: Latin, Arabic, Hebrew, Devanagari and CJK, with font fallback, a caret that respects graphemes and rendering to an image.

## Install

```sh
go get github.com/trogonengine/trogon@latest
```

Needs Go 1.27 or later.

## Lay out a label

```go
package main

import (
	"fmt"

	"github.com/trogonengine/trogon/presentation/text/shape"
)

func main() {
	var shaper shape.Shaper
	line := shaper.Layout("مرحبًا Ana", 24, false)
	fmt.Println(line.RTL(), line.Width())
}
```

Keep one shaper per host: it keeps the lines it laid out recently, and `Render` keeps recent pixels, so drawing the same label every frame costs a copy. `RenderInto` reuses an image you keep. A game adds its own fallback fonts with `Shaper.AddFamily`. Caret and selection offsets count UTF-8 bytes. For translated labels, load `en.json` and an optional locale file with `text.Load`, then pass the result of `Catalog.Format` to `Layout`. The [selection test](layout_test.go) demonstrates that flow.

## Wrap a paragraph

```go
p := shaper.Paragraph(dialogue, shape.Options{
	Size:     18,
	MaxWidth: 320,              // wrap after spaces and hyphens, between CJK characters
	MaxLines: 3,                // keep three lines
	Ellipsis: shape.Ellipsis,   // and end the third with "…"
	Align:    shape.AlignStart, // right in a right-to-left paragraph
})
img := p.Render(320, int(p.Height), 0, 0, color.White)
```

`"\n"` starts a new paragraph, each with its own direction unless `Options.Direction` sets one. A tab is as wide as a space. A word wider than the box breaks between graphemes. `Width` and `Height` measure the result, and each line has its position and its byte range in the text. The shaper keeps recent paragraphs: laying out unchanged text again returns the same `*Paragraph` without allocating, so a UI can call it every frame.

## Translate

The root package reads JSON catalogs. Import `github.com/trogonengine/trogon/presentation/text/shape` for layout, fallback, selection and rendering.

## Fonts

Inter Regular and Bold, Noto Sans Arabic, Noto Sans Hebrew and Noto Sans Devanagari are embedded in [fonts](fonts/README.md). Include their [SIL Open Font License and copyright notices](fonts/OFL.txt) when redistributing the fonts. CJK fallback uses a system font. It may be a collection (`.ttc`) or a variable font, and bold text uses its weight axis. Set `TROGON_CJK_FONT` to try a font file first. The shaper then checks fontconfig and common system and user font paths on Windows and macOS.

Studio calls `shape.WarmSystemFonts()` in a background task at startup. Games can call it during loading to avoid discovering CJK and emoji fonts on the first frame that uses them. Set any font overrides before calling it.

A game registers its own fonts by family name, from bytes or from its assets:

```go
fonts := new(shape.Fonts) // or shape.DefaultFonts, which every shaper without Fonts uses
// Every weight and style in the collection, read from the fonts.
err := fonts.RegisterFS(assets, "Harbour", "fonts/Harbour.ttc")
// Or name the weight and style yourself.
err = fonts.RegisterAs("Harbour", 700, false, boldBytes)
shaper := shape.Shaper{Fonts: fonts}
line := shaper.LayoutFont("Ahoy", 24, shape.Font{Family: "Harbour", Weight: 700})
```

Weight and style come from the font unless given. A request takes the same style first, then the closest weight; a variable font is drawn at the requested weight. When several fonts can draw that weight, the one registered for the closest weight is used, so a bold font still serves 700 beside a variable one. Characters the family lacks fall back to the embedded fonts, then to the system CJK and emoji fonts. Registering the same family, weight and style again replaces the face, so a reloaded asset shows at the next layout. `SetDefault` makes a family the one for text without a family, the UI's included. Bad data returns an error wrapping `shape.ErrFont`. `Fonts` is safe for concurrent use.

Hosts that take the engine's contracts get the same shaper as a `contracts/ui.FontShaper` from `shaper.FontShaper()`: `LayoutFont` and `Paragraph` with the contract's `TextFont` and `TextOptions`. `*shape.Fonts` is a `contracts/ui.TextFonts`, so a game can register its fonts through the contract too.

For joined emoji, install an outline font such as Noto Emoji. Set `TROGON_EMOJI_FONT` to its TTF or OTF path before the shaper first sees a supplementary pictograph. The shaper tries this file first, then fontconfig and common outline font paths on Windows and macOS. It checks for a drawable 👨‍👩‍👧 ligature and skips files over 32 MiB. Bitmap and colour layers are not rendered. Without a suitable font, missing glyphs can still appear, but a joined family remains one editing cluster.

## Test

```sh
GOWORK=off go test ./...
```

## Releases and license

[Engine version](../../VERSION) · [Release policy](https://trogonengine.github.io/docs/trogon/versions/)

[GPL v3](../../LICENSE).
