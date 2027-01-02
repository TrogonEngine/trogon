package app

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/theme"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// settingsProbe records the text settings it is drawn with.
type settingsProbe struct {
	glowing
	seen []primitives.TextSettings
}

func (p *settingsProbe) Draw(ctx widget.Context, _ widget.Canvas) {
	p.seen = append(p.seen, primitives.TextSettingsOf(ctx))
}

func newSettingsProbe(boundary bool) *settingsProbe {
	p := &settingsProbe{glowing: *newGlowing(0)}
	p.SetRepaintBoundary(boundary)
	return p
}

// On the GPU path a change records every boundary again, and once only.
func TestTextSettings_Layers(t *testing.T) {
	old := primitives.TextSettings{Antialias: textfx.Off}
	a := New(WithTextSettings(old))
	probes := map[string]*settingsProbe{"plain": newSettingsProbe(false), "boundary": newSettingsProbe(true), "legacy": newSettingsProbe(false), "scope": newSettingsProbe(true)}
	a.SetRoot(primitives.Box(probes["plain"], probes["boundary"], primitives.NewRepaintBoundary(probes["legacy"]), primitives.ThemeScope(theme.DefaultDark(), primitives.Box(probes["scope"]))))
	over := newSettingsProbe(true)
	a.Frame()
	a.Window().Context().OverlayManager().PushOverlay(over, nil)
	paint := func() {
		a.Frame()
		PaintBoundaryLayersWithContext(a.Window().Root(), nil, a.Window().Context())
		for _, w := range a.Window().OverlayContentWidgets() {
			PaintBoundaryLayersWithContext(w, nil, a.Window().Context())
		}
	}
	paint()
	paint()
	now := primitives.TextSettings{NoEffects: true}
	a.SetTextSettings(now)
	if a.TextSettings() != now || !a.Window().NeedsRedraw() {
		t.Errorf("the window has %+v, and needs a redraw: %v", a.TextSettings(), a.Window().NeedsRedraw())
	}
	paint()
	paint()
	probes["overlay"] = over
	for name, p := range probes {
		if len(p.seen) != 2 || p.seen[0] != old || p.seen[1] != now {
			t.Errorf("%s was drawn with %+v, want %+v and then %+v", name, p.seen, old, now)
		}
	}
}

// A context that is not the window's passes the settings on.
func TestTextSettings_Contexts(t *testing.T) {
	ctx := widget.NewContext()
	want := primitives.TextSettings{Antialias: textfx.High}
	primitives.SetTextSettings(ctx, want)
	type other struct{ widget.Context } // hides what is optional
	type values struct {
		widget.Context
		widget.ValueProvider
	}
	scope := primitives.ThemeScope(theme.DefaultDark(), primitives.Box())
	for name, tt := range map[string]struct {
		ctx  widget.Context
		want primitives.TextSettings
	}{
		"none":          {nil, primitives.TextSettings{}},
		"new":           {widget.NewContext(), primitives.TextSettings{}},
		"scope":         {scope.ScopeContext(ctx), want},
		"wrapped":       {scope.ScopeContext(values{ctx, ctx}), want},
		"without value": {scope.ScopeContext(other{ctx}), primitives.TextSettings{}},
	} {
		if got := primitives.TextSettingsOf(tt.ctx); got != tt.want {
			t.Errorf("%s: %+v, want %+v", name, got, tt.want)
		}
	}
}
