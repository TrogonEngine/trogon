package render_test

import (
	"slices"
	"testing"

	gg "github.com/trogonengine/canvas"
	"github.com/trogonengine/trogon/presentation/text/fonts"
	"github.com/trogonengine/trogon/presentation/ui/drawing/render"
	"github.com/trogonengine/trogon/presentation/ui/theme"
	"github.com/trogonengine/trogon/presentation/ui/theme/font"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

func TestMeasureText(t *testing.T) {
	dc := gg.NewContext(200, 40)
	defer func() { _ = dc.Close() }()
	canvas := render.NewCanvas(dc, 200, 40)

	size := render.MeasureText(nil, "Hello, GoGPU!", widget.TextStyle{FontSize: 14})
	painted := canvas.MeasureText("Hello, GoGPU!", 14, false)
	if size.Width < painted || size.Width > painted*1.05 {
		t.Errorf("width = %v, canvas paints %v", size.Width, painted)
	}
	if size.Height != 17 {
		t.Errorf("height = %v, want the font's line height 17", size.Height)
	}
}

func TestWrapText(t *testing.T) {
	style := widget.TextStyle{FontSize: 14}
	width := render.MeasureText(nil, "two words", style).Width
	got := render.WrapText(nil, "two words here\nand a newline", style, width)
	if want := []string{"two words", "here", "and a", "newline"}; !slices.Equal(got, want) {
		t.Errorf("WrapText = %q, want %q", got, want)
	}
	if got := render.WrapText(nil, "two words here\nand", style, 0); len(got) != 2 {
		t.Errorf("WrapText without a width = %q, want two lines", got)
	}
}

func TestRegisterFontFamily(t *testing.T) {
	err := render.RegisterFontFamily(font.Family{Name: "PublicFaces", Faces: []font.Face{
		{Weight: font.Regular, Style: font.Normal, Data: fonts.InterBold},
		{Weight: font.Bold, Style: font.Normal, Data: fonts.InterRegular},
	}})
	if err != nil {
		t.Fatal(err)
	}
	th := theme.DefaultLight()
	th.Typography.FontFamily = "PublicFaces"
	ctx := widget.NewContext()
	ctx.SetThemeProvider(th)

	regular := widget.TextStyle{FontSize: 14}
	bold := widget.TextStyle{FontSize: 14, Bold: true}
	if got, want := render.MeasureText(ctx, "Wave", regular), render.MeasureText(nil, "Wave", bold); got != want {
		t.Errorf("regular face measures %v, want %v", got, want)
	}
	if got, want := render.MeasureText(ctx, "Wave", bold), render.MeasureText(nil, "Wave", regular); got != want {
		t.Errorf("bold face measures %v, want %v", got, want)
	}

	if err := render.RegisterFontFamily(font.Family{Name: "Broken", Faces: []font.Face{{Data: []byte("no")}}}); err == nil {
		t.Error("an invalid font was accepted")
	}
}
