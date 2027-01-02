package offscreen

import (
	"slices"
	"testing"

	"github.com/trogonengine/trogon/presentation/text/fonts"
	"github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/drawing/render"
	"github.com/trogonengine/trogon/presentation/ui/theme"
	"github.com/trogonengine/trogon/presentation/ui/theme/font"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// A theme's family reaches the pixels of the widgets that draw text: Inter
// Bold registered as a family looks like bold text in the default font.
func TestThemeFamilyIsPainted(t *testing.T) {
	err := render.RegisterFontFamily(font.Family{Name: "OffscreenBold", Faces: []font.Face{
		{Weight: font.Regular, Style: font.Normal, Data: fonts.InterBold},
	}})
	if err != nil {
		t.Fatal(err)
	}
	themed := func(family string) *theme.Theme {
		th := theme.DefaultLight()
		th.Typography.FontFamily = family
		return th
	}
	picture := func(th widget.ThemeProvider, w widget.Widget) []byte {
		r := NewRenderer(200, 60, WithTheme(th), WithBackground(widget.ColorWhite))
		r.Render(w)
		return r.Image().Pix
	}
	text := func() *primitives.TextWidget { return primitives.Text("Wave after wave") }

	family := picture(themed("OffscreenBold"), text())
	if !slices.Equal(family, picture(themed("System"), text().Bold())) {
		t.Error("text is not painted in the theme's family")
	}
	plain := picture(themed("System"), text())
	if slices.Equal(family, plain) {
		t.Error("the theme's family changed nothing")
	}
	if !slices.Equal(plain, picture(themed("Not Registered"), text())) {
		t.Error("text without a registered family is not painted in the default font")
	}
	scoped := primitives.ThemeScope(themed("OffscreenBold"), primitives.NewRepaintBoundary(text()))
	if slices.Equal(picture(themed("System"), scoped), picture(themed("System"), primitives.NewRepaintBoundary(text()))) {
		t.Error("the scoped family is not painted in a boundary")
	}
	save := func() widget.Widget {
		return primitives.Box(button.New(button.Text("Save"), button.VariantOpt(button.Outlined)))
	}
	if slices.Equal(picture(themed("OffscreenBold"), save()), picture(themed("System"), save())) {
		t.Error("a button ignores the theme's family")
	}
}
