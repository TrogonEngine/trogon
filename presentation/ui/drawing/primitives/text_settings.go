package primitives

import (
	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// TextSettings are how the texts of a window look, for what a user chooses in
// the options of a program. They hold for every [TextWidget] and the label of
// every button, whatever theme they have. Other controls draw their texts as
// ever. Set them with app.App.SetTextSettings, also while the window is open.
type TextSettings struct {
	// Antialias is how smooth texts are that do not say it themselves, as
	// [TextWidget.Antialias] does.
	Antialias textfx.Antialias
	// NoEffects shows texts without their effects, in the color of their last
	// [textfx.Fill]. They do not move, and need no memory for pictures.
	NoEffects bool
}

type textSettingsKey struct{}

// TextSettingsOf returns the settings of the window that ctx belongs to.
func TextSettingsOf(ctx widget.Context) TextSettings {
	if p, ok := ctx.(widget.ValueProvider); ok {
		s, _ := p.Value(textSettingsKey{}).(TextSettings)
		return s
	}
	return TextSettings{}
}

// SetTextSettings changes the settings of a context, for programs that make
// one themselves. It draws nothing again.
func SetTextSettings(ctx *widget.ContextImpl, s TextSettings) { ctx.SetValue(textSettingsKey{}, s) }
