package theme

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/widget"
)

func TestThemeTextFonts(t *testing.T) {
	th := DefaultLight()
	if got := th.TextFonts(); !got.Equal(widget.TextFonts{}) {
		t.Errorf("default theme chooses %+v", got)
	}
	typography := th.Typography.WithFontFamily("Noto Sans")
	typography = typography.WithFontFallback("Noto Sans Arabic", "Noto Sans CJK")
	want := widget.TextFonts{Family: "Noto Sans", Fallback: []string{"Noto Sans Arabic", "Noto Sans CJK"}}
	if got := th.WithTypography(&typography).ScaleTypography(1.5).TextFonts(); !got.Equal(want) {
		t.Errorf("TextFonts = %+v, want %+v", got, want)
	}
	if th.Typography.FontFallback != nil {
		t.Error("WithFontFallback changed the original")
	}
	if got := (*Theme)(nil).TextFonts(); !got.Equal(widget.TextFonts{}) {
		t.Errorf("nil theme chooses %+v", got)
	}
}
