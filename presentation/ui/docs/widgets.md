# Getting started with Trogon UI

Build a desktop window with a label and a button, then try other widgets and themes in the gallery.

## Installation

Use the [Trogon Go toolchain](../../../TROGON_GO_VERSION) for native builds. In an empty directory, create a module and install Trogon UI.

```sh
go mod init example.com/hello
go get github.com/trogonengine/trogon@main
```

## Minimal Application

Save this as `main.go`. The platform package provides the window, `app.New` manages the widget tree and `desktop.Run` handles drawing and input.

```go
package main

import (
	"fmt"
	"log"

	_ "github.com/trogonengine/canvas/gpu"
	"github.com/trogonengine/platform"
	"github.com/trogonengine/trogon/presentation/ui/app"
	"github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/desktop"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/theme/material3"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

func main() {
	gogpuApp := gogpu.NewApp(gogpu.DefaultConfig().
		WithTitle("My First App").
		WithSize(600, 400))

	m3 := material3.New(widget.Hex(0x6750A4))

	uiApp := app.New(
		app.WithWindowProvider(gogpuApp),
		app.WithPlatformProvider(gogpuApp),
		app.WithEventSource(gogpuApp.EventSource()),
		app.WithTheme(m3.AsTheme()),
	)
	uiApp.SetRoot(
		primitives.Box(
			primitives.Text("Hello, Trogon!").FontSize(24).Bold(),
			button.New(
				button.TextOpt("Click Me"),
				button.OnClick(func() { fmt.Println("Clicked!") }),
				button.PainterOpt(material3.ButtonPainter{Theme: m3}),
			),
		).Padding(24).Gap(12),
	)

	if err := desktop.Run(gogpuApp, uiApp); err != nil {
		log.Fatal(err)
	}
}
```

Run the program and click **Click Me**. The terminal should print `Clicked!`.

```sh
go mod tidy
go run .
```

## Layout with Box, HBox, VBox

`primitives.Box` is the primary layout container. Children stack vertically
by default. Use `HBox` for horizontal layout or `VBox` for explicit vertical.

```go
// Vertical stack (default)
column := primitives.Box(
    primitives.Text("Title").FontSize(20).Bold(),
    primitives.Text("Subtitle").FontSize(14),
).Padding(16).Gap(8)

// Horizontal row
row := primitives.HBox(
    primitives.Text("Left"),
    primitives.Text("Right"),
).Gap(12)

// Card with background, border, shadow
card := primitives.Box(
    primitives.Text("Card content"),
).
    Padding(24).
    Background(widget.RGBA8(255, 255, 255, 255)).
    Rounded(12).
    BorderStyle(1, widget.RGBA8(200, 200, 200, 255)).
    ShadowLevel(2)

// Fixed dimensions
header := primitives.Box(
    primitives.Text("Header"),
).Height(64).Background(widget.Hex(0x6750A4))
```

---

## Interactive Widgets

All interactive widgets use functional options for construction and support
pluggable painters for design-system independence.

### Button

```go
btn := button.New(
    button.TextOpt("Submit"),
    button.OnClick(func() { fmt.Println("submitted") }),
    button.VariantOpt(button.Filled),   // Filled, Outlined, TextOnly, Tonal
    button.SizeOpt(button.Medium),      // Small, Medium, Large
    button.PainterOpt(material3.ButtonPainter{Theme: m3}),
)
```

### Checkbox

```go
cb := checkbox.New(
    checkbox.LabelOpt("Accept terms"),
    checkbox.Checked(true),
    checkbox.OnToggle(func(checked bool) {
        fmt.Println("checked:", checked)
    }),
)
```

### Radio Group

```go
rg := radio.NewGroup(
    radio.Items(
        radio.ItemDef{Value: "sm", Label: "Small"},
        radio.ItemDef{Value: "md", Label: "Medium"},
        radio.ItemDef{Value: "lg", Label: "Large"},
    ),
    radio.Selected("md"),
    radio.OnChange(func(v string) { fmt.Println("size:", v) }),
)
```

### Dropdown

```go
dd := dropdown.New(
    dropdown.Items("Red", "Green", "Blue"),
    dropdown.Placeholder("Pick a color"),
    dropdown.OnChange(func(idx int, val string) {
        fmt.Println("color:", val)
    }),
)
```

### Slider

```go
s := slider.New(
    slider.Min(0),
    slider.Max(100),
    slider.Value(50),
    slider.OnChange(func(v float32) {
        fmt.Printf("value: %.0f\n", v)
    }),
)
```

### TextField

```go
tf := textfield.New(
    textfield.Placeholder("Enter your name"),
    textfield.OnChange(func(text string) {
        fmt.Println("input:", text)
    }),
)
```

---

## Theming

The [gallery](../../../examples/ui/gallery/) compares Material Design 3, DevTools, Fluent and Cupertino. Choose a theme and pass its painters to the widgets you use.

### DevTools

```go
import "github.com/trogonengine/trogon/presentation/ui/theme/devtools"

painters := devtools.NewPainters(devtools.NewDarkTheme())
btn := button.New(
    button.TextOpt("DevTools Button"),
    button.PainterOpt(painters.Button),
)
```

### Material Design 3

```go
import "github.com/trogonengine/trogon/presentation/ui/theme/material3"

m3 := material3.New(widget.Hex(0x6750A4)) // seed color

btn := button.New(
    button.TextOpt("M3 Button"),
    button.PainterOpt(material3.ButtonPainter{Theme: m3}),
)
```

### Fluent Design (Windows)

```go
import "github.com/trogonengine/trogon/presentation/ui/theme/fluent"

fl := fluent.NewTheme() // default Windows accent blue
// fl := fluent.NewDarkTheme() // dark variant

btn := button.New(
    button.TextOpt("Fluent Button"),
    button.PainterOpt(fluent.ButtonPainter{Theme: fl}),
)
```

### Cupertino (Apple HIG)

```go
import "github.com/trogonengine/trogon/presentation/ui/theme/cupertino"

cu := cupertino.NewTheme()
// cu := cupertino.NewDarkTheme()

btn := button.New(
    button.TextOpt("Cupertino Button"),
    button.PainterOpt(cupertino.ButtonPainter{Theme: cu}),
)
```

---

## Reactive State with Signals

The `state` package provides reactive primitives that automatically
invalidate widgets when values change.

### Signal (read-write)

```go
import "github.com/trogonengine/trogon/presentation/ui/state"

count := state.NewSignal(0)

// Bind to a button label
btn := button.New(
    button.TextSignal(state.NewComputed(func() string {
        return fmt.Sprintf("Count: %d", count.Get())
    })),
    button.OnClick(func() {
        count.Set(count.Get() + 1)
    }),
)
```

### Two-Way Binding

Stateful widgets like checkbox, slider, and dropdown support two-way
signal bindings. The widget both reads from and writes to the signal:

```go
volume := state.NewSignal[float32](50)

s := slider.New(
    slider.Min(0),
    slider.Max(100),
    slider.ValueSignal(volume), // two-way: reads AND writes
)

// volume.Get() always reflects the slider's current value
```

### Computed Values

```go
firstName := state.NewSignal("John")
lastName := state.NewSignal("Doe")

fullName := state.NewComputed(func() string {
    return firstName.Get() + " " + lastName.Get()
})

label := primitives.Text("").ContentSignal(fullName)
```

---

## Custom Widgets

Implement the `widget.Widget` interface to create custom widgets. Embed
`widget.WidgetBase` for common functionality (bounds, visibility, enabled).

```go
type Counter struct {
    widget.WidgetBase
    count int
}

func NewCounter() *Counter {
    c := &Counter{}
    c.SetVisible(true)
    c.SetEnabled(true)
    return c
}

func (c *Counter) Layout(ctx widget.Context, cons geometry.Constraints) geometry.Size {
    return cons.Constrain(geometry.Sz(120, 40))
}

func (c *Counter) Draw(ctx widget.Context, canvas widget.Canvas) {
    b := c.Bounds()
    canvas.FillRect(b, widget.RGBA8(240, 240, 240, 255))
    canvas.DrawText(fmt.Sprintf("Count: %d", c.count), b.X+8, b.Y+28,
        widget.RGBA8(0, 0, 0, 255), 16)
}

func (c *Counter) Event(ctx widget.Context, e event.Event) bool {
    if me, ok := e.(*event.MouseEvent); ok && me.MouseType == event.MousePress {
        if c.Bounds().Contains(me.Position) {
            c.count++
            c.MarkDirty()
            return true
        }
    }
    return false
}

func (c *Counter) Children() []widget.Widget { return nil }
```

For production widgets, define a `Painter` interface to separate behavior
from rendering, allowing different design systems to style the widget:

```go
// In your widget package:
type CounterPainter interface {
    PaintCounter(canvas widget.Canvas, state *CounterPaintState)
}

// In theme/material3/:
type CounterPainter struct{ Theme *Theme }
func (p CounterPainter) PaintCounter(canvas widget.Canvas, state *CounterPaintState) {
    // Material 3 styled rendering
}
```

---

## Scale and Text Size

All lengths in the toolkit are units, not pixels: of the layout, of a font size and of a pointer position. A unit has as many pixels as

    display scale × text size of the system × scale of the program

The first two are applied without your doing. The third is yours, such as for an options menu:

```go
uiApp := app.New(
    app.WithWindowProvider(gogpuApp),
    app.WithPlatformProvider(gogpuApp), // also tells the text size of the system
    app.WithEventSource(gogpuApp.EventSource()),
    app.WithScale(1.25),                // at the start
)

slider.New(
    slider.Min(0.75), slider.Max(2), slider.Step(0.25),
    slider.Value(uiApp.Scale()),
    slider.OnCommit(uiApp.SetScale),    // while the window is open
)
```

The whole interface changes, not only the texts, as a page does when a browser zooms. The layout gets a window with fewer units, so let it react to that: wrap rows, put long content in a scroll view. Apply a slider when it is let go (`OnCommit`), as it moves away under the pointer while the interface grows.

- `App.SetScale` keeps the scale between 0.5 and 4. `App.Scale` returns it.
- `app.WithSystemTextSize(false)` ignores the system's text size, for a program with a setting of its own.
- `App.Zoom` is both together. You need it only for positions that you take from the platform yourself, such as in a hit-test callback of a window without a frame: divide them by the zoom before you compare them with the bounds of a widget.
- `offscreen.Window` gets the scale of the display in `Resize`, and ignores the system's text size unless an option turns it on. Its `SetScale` works as in any window.
- A widget that allocates textures of its own gets the pixels of a unit from `ctx.Scale()`.

From the repository root, try `go run ./examples/ui/gallery -scale 1.5`.

---

## Examples

The `examples/ui/` directory contains working applications:

| Example | Description |
|---------|-------------|
| `examples/ui/hello/` | Widget demo with checkboxes, radio buttons, ListView |
| `examples/ui/signals/` | Reactive state management patterns |
| `examples/ui/hud/` | A HUD of your own for a game: shapes in files, a widget and a style in Go |
| `examples/ui/taskmanager/` | Full task manager with charts, tables, animations |
| `examples/ui/gallery/` | Compare widget styles across four design systems |

Run the gallery from the repository root.

```bash
cd examples/ui/gallery
go run .
```

---

## Next Steps

- [Design a screen](https://trogonengine.github.io/docs/ui/screens/) and reload it on save.
- [Create custom widgets and themes](https://trogonengine.github.io/docs/ui/extensions/).
- Explore the [architecture](https://trogonengine.github.io/docs/ui/architecture/) and [render pipeline](https://trogonengine.github.io/docs/ui/render-pipeline/).
