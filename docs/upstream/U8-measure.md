# U8 measurement with a custom shaper

[gg issue 577](https://github.com/gogpu/gg/issues/577) was filed on 2026-12-12 after reproducing the bug in the pinned module. The reporter checked the MIT licence and [reporting policy](https://github.com/gogpu/gg/blob/v0.52.9/CONTRIBUTING.md#reporting-issues).

The [Arabic shaping case](shaped-text.md#problem) from [TestArabicShaping](https://github.com/TrogonEngine/trogon/blob/main/presentation/text/shape/shape_test.go) was repeated with `NotoSansArabic[wght].ttf` on Linux and the adapter in the shape probe. At size 40 go-text v0.3.5 produced 12 glyphs with a total advance of 213 px. Both gg measurement calls returned 285 px. The older 198 px reference uses a different font file. This run leaves the text-stack decision open.

The following standalone reproduction needs no system font. Run it with the versions below and compare the advances. To verify an upstream fix use the same probe against the new release, then repeat the Arabic comparison with the same font on both paths. The UI gate requires a difference of at most 2 px.

When a custom shaper is installed with `text.SetShaper`, the advance returned by `text.Measure` and `Context.MeasureString` disagrees with the glyphs from `text.Shape`. This breaks alignment and wrapping when laying out a single line for vector drawing. For example, using go-text/typesetting v0.3.5 with Noto Sans Arabic variable at size 40, I measured 285 px for `السلام عليكم` while the shaped advances totalled 213 px.

### Reproduction

Go 1.27.1, Linux amd64, CGO_ENABLED=0, github.com/gogpu/gg v0.52.9, golang.org/x/image v0.45.0. The probe uses Go Regular and deliberately adds 32 px to one advance to isolate the hook from script and font support.

```go
package main

import (
	"fmt"
	"github.com/gogpu/gg"
	"github.com/gogpu/gg/text"
	"golang.org/x/image/font/gofont/goregular"
)

type probe struct{ calls int }

func (p *probe) Shape(s string, face text.Face) []text.ShapedGlyph {
	p.calls++
	glyphs := text.NewOwnShaper().Shape(s, face)
	glyphs[len(glyphs)-1].XAdvance += 32
	return glyphs
}
func main() {
	src, err := text.NewFontSource(goregular.TTF)
	if err != nil {
		panic(err)
	}
	f := src.Face(24)
	ctx := gg.NewContext(256, 80)
	ctx.SetFont(f)
	p := new(probe)
	text.SetShaper(p)
	defer text.SetShaper(nil)
	const s = "A"
	var width float64
	for _, g := range text.Shape(s, f) {
		width += g.XAdvance
	}
	fmt.Printf("Shape %.2f calls=%d\n", width, p.calls)
	w, _ := text.Measure(s, f)
	fmt.Printf("Measure %.2f calls=%d\n", w, p.calls)
	w, _ = ctx.MeasureString(s)
	fmt.Printf("MeasureString %.2f calls=%d\n", w, p.calls)
}
```

### Actual output

```text
Shape 48.01 calls=1
Measure 16.00 calls=1
MeasureString 16.00 calls=1
```

### Expected behavior

Both measurement APIs should report the shaped advance of about 48 px for this single horizontal run. The call count illustrates that neither measurement consults the installed shaper. There is no error or panic.

At f953763a, `text.Measure` still calls `face.Advance` and `sourceFace.Advance` sums per-rune advances. Is the intended contract for these methods to follow the active shaper, or should callers use a separate shaped measurement API?

Written with AI-assisted tools.
