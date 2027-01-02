package primitives_test

import (
	"testing"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/core/dropdown"
	"github.com/trogonengine/trogon/presentation/ui/core/menu"
	"github.com/trogonengine/trogon/presentation/ui/core/popover"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/uitest"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// fontTheme is a theme that chooses fonts.
type fontTheme struct {
	darkThemeMock
	fonts widget.TextFonts
}

func (t *fontTheme) TextFonts() widget.TextFonts { return t.fonts }

// fontCanvas records the family each text is painted in.
type fontCanvas struct {
	uitest.MockCanvas
	fonts widget.TextFonts
	drawn map[string]string
}

func (c *fontCanvas) SetTextFonts(f widget.TextFonts) { c.fonts = f }
func (c *fontCanvas) TextFonts() widget.TextFonts     { return c.fonts }
func (c *fontCanvas) DrawText(s string, _ geometry.Rect, _ float32, _ widget.Color, _ bool, _ widget.TextAlign) {
	if c.drawn == nil {
		c.drawn = map[string]string{}
	}
	c.drawn[s] = c.fonts.Family
}

func TestThemeScopeFonts(t *testing.T) {
	app := &fontTheme{fonts: widget.TextFonts{Family: "App", Fallback: []string{"AppFallback"}}}
	family := &fontTheme{fonts: widget.TextFonts{Family: "Panel"}}
	fallback := &fontTheme{fonts: widget.TextFonts{Fallback: []string{"PanelFallback"}}}
	none := &fontTheme{fonts: widget.TextFonts{Fallback: []string{}}}

	window := widget.NewContext()
	window.SetThemeProvider(app)
	mock := uitest.NewMockContext()
	mock.ThemeVal = app
	for name, ctx := range map[string]widget.Context{"window context": window, "other context": mock} {
		for _, tt := range []struct {
			scopes []widget.ThemeProvider
			want   widget.TextFonts
		}{
			{[]widget.ThemeProvider{nil}, app.fonts},
			{[]widget.ThemeProvider{&darkThemeMock{}}, app.fonts},
			{[]widget.ThemeProvider{family}, widget.TextFonts{Family: "Panel", Fallback: []string{"AppFallback"}}},
			{[]widget.ThemeProvider{family, fallback}, widget.TextFonts{Family: "Panel", Fallback: []string{"PanelFallback"}}},
			{[]widget.ThemeProvider{family, none}, widget.TextFonts{Family: "Panel"}},
		} {
			scoped := ctx
			for _, theme := range tt.scopes {
				scoped = primitives.ThemeScope(theme).ScopeContext(scoped)
			}
			if got := widget.TextFontsOf(scoped); !got.Equal(tt.want) {
				t.Errorf("%s in %d scopes: %+v, want %+v", name, len(tt.scopes), got, tt.want)
			}
			if inner := tt.scopes[len(tt.scopes)-1]; inner != nil && scoped.ThemeProvider() != inner {
				t.Errorf("%s: theme is %v, want the innermost", name, scoped.ThemeProvider())
			}
		}
	}
}

func TestThemeScopePaintsOnlyItsSubtree(t *testing.T) {
	canvas := &fontCanvas{}
	ctx := widget.NewContext()
	root := primitives.Box(
		primitives.Text("before"),
		primitives.ThemeScope(&fontTheme{fonts: widget.TextFonts{Family: "Panel"}}, primitives.Text("inside")),
		primitives.Text("after"),
	)
	root.Layout(ctx, geometry.Loose(geometry.Sz(400, 400)))
	widget.DrawTree(root, ctx, canvas)
	for s, want := range map[string]string{"before": "", "inside": "Panel", "after": ""} {
		if got, ok := canvas.drawn[s]; !ok || got != want {
			t.Errorf("%q painted in %q (drawn: %v), want %q", s, got, ok, want)
		}
	}
}

func TestThemeScopeSetThemeLaysOutAgainForNewFonts(t *testing.T) {
	layouts := 0
	child := &themeRecorderWidget{}
	scope := primitives.ThemeScope(&fontTheme{}, child)
	root := primitives.Box(scope)
	ctx := widget.NewContext()
	layout := func() {
		child.lastTheme = nil
		widget.LayoutChild(root, ctx, geometry.Loose(geometry.Sz(100, 100)))
		if child.lastTheme != nil {
			layouts++
		}
	}
	layout()
	layout()
	if layouts != 1 {
		t.Fatalf("%d layouts, want the second one cached", layouts)
	}
	scope.SetTheme(&darkThemeMock{}) // colors only
	layout()
	if layouts != 1 {
		t.Error("a theme with the same fonts laid the subtree out again")
	}
	scope.SetTheme(&fontTheme{fonts: widget.TextFonts{Family: "Panel"}})
	layout()
	if layouts != 2 {
		t.Error("a theme with other fonts did not lay the subtree out again")
	}
}

type captureOverlays struct{ top widget.Widget }

func (c *captureOverlays) PushOverlay(w widget.Widget, _ func()) { c.top = w }
func (c *captureOverlays) PopOverlay()                           {}
func (c *captureOverlays) RemoveOverlay(widget.Widget)           {}

// The window draws popups with its own context, outside the scope that opened
// them, but their text was measured in the scope's fonts.
func TestPopupsPaintWithTheFontsTheyWereMeasuredWith(t *testing.T) {
	overlays := &captureOverlays{}
	window := widget.NewContext()
	window.SetWindowSize(geometry.Sz(800, 600))
	window.SetOverlayManager(overlays)
	scoped := primitives.ThemeScope(&fontTheme{fonts: widget.TextFonts{Family: "Panel"}}).ScopeContext(window)

	for _, tt := range []struct {
		text string
		open func()
	}{
		{"Copy", func() {
			menu.NewContextMenu([]menu.MenuItem{{Label: "Copy"}}).Show(scoped, geometry.Pt(10, 10))
		}},
		{"Linear", func() {
			d := dropdown.New(dropdown.Items("Linear", "Nearest"))
			d.SetBounds(geometry.NewRect(0, 0, 200, 40))
			d.Open(scoped)
		}},
		{"Saves it", func() {
			tip := popover.NewTooltip(popover.TooltipText("Saves it"), popover.Delay(0),
				popover.TriggerWidget(primitives.Text("Save")))
			window.SetNow(time.Unix(1, 0))
			tip.Event(scoped, event.NewMouseEvent(event.MouseEnter, event.ButtonNone, 0, geometry.Pt(1, 1), geometry.Pt(1, 1), 0))
			tip.Layout(scoped, geometry.Loose(geometry.Sz(100, 100)))
		}},
	} {
		overlays.top = nil
		tt.open()
		if overlays.top == nil {
			t.Errorf("%q did not open", tt.text)
			continue
		}
		canvas := &fontCanvas{}
		overlays.top.Draw(window, canvas)
		if got := canvas.drawn[tt.text]; got != "Panel" {
			t.Errorf("%q painted in %q, want the scope's family", tt.text, got)
		}
		if canvas.fonts.Family != "" {
			t.Errorf("%q left the canvas with family %q", tt.text, canvas.fonts.Family)
		}
	}
}
