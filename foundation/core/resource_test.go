package core_test

import (
	"io"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
)

type settings struct{ vsync bool }

type meters float32

type seconds float32

func TestResourceSetGet(t *testing.T) {
	app := core.NewApp()

	if _, ok := app.Resource[*settings](); ok {
		t.Fatal("Resource on an empty registry reported present")
	}
	if app.HasResource[*settings]() {
		t.Fatal("HasResource on an empty registry = true")
	}

	s := &settings{vsync: true}
	app.SetResource(s) // T inferred as *settings
	got, ok := app.Resource[*settings]()
	if !ok || got != s {
		t.Fatalf("Resource[*settings]() = %p, %v; want %p, true", got, ok, s)
	}
	if !app.HasResource[*settings]() {
		t.Error("HasResource[*settings]() = false after SetResource")
	}

	// Replacing keeps a single value.
	s2 := &settings{}
	app.SetResource(s2)
	if got := app.MustResource[*settings](); got != s2 {
		t.Errorf("after replace, MustResource = %p, want %p", got, s2)
	}

	if !app.RemoveResource[*settings]() {
		t.Error("RemoveResource = false for a set resource")
	}
	if app.RemoveResource[*settings]() {
		t.Error("RemoveResource = true for a removed resource")
	}
	if app.HasResource[*settings]() {
		t.Error("resource still present after RemoveResource")
	}
}

func TestResourceTypesAreExact(t *testing.T) {
	app := core.NewApp()
	app.SetResource(meters(3))
	app.SetResource(seconds(5))
	app.SetResource(settings{vsync: true})

	if got := app.MustResource[meters](); got != 3 {
		t.Errorf("meters = %v, want 3", got)
	}
	if got := app.MustResource[seconds](); got != 5 {
		t.Errorf("seconds = %v, want 5", got)
	}
	if _, ok := app.Resource[float32](); ok {
		t.Error("underlying type float32 matched a named type")
	}
	if _, ok := app.Resource[*settings](); ok {
		t.Error("*settings matched a stored settings value")
	}
	if got := app.MustResource[settings](); !got.vsync {
		t.Error("settings value lost")
	}
}

func TestResourceInterfaceType(t *testing.T) {
	app := core.NewApp()

	// Stored under the interface type, not the dynamic type.
	r := strings.NewReader("x")
	app.SetResource[io.Reader](r)
	if got, ok := app.Resource[io.Reader](); !ok || got != r {
		t.Errorf("Resource[io.Reader]() = %v, %v; want the reader", got, ok)
	}
	if app.HasResource[*strings.Reader]() {
		t.Error("dynamic type *strings.Reader matched a resource stored as io.Reader")
	}

	// A nil interface value is still a present resource.
	app.SetResource[io.Writer](nil)
	got, ok := app.Resource[io.Writer]()
	if !ok || got != nil {
		t.Errorf("Resource[io.Writer]() = %v, %v; want nil, true", got, ok)
	}
}

func TestMustResourcePanicsWithTypeName(t *testing.T) {
	tests := []struct {
		name string
		call func(*core.App)
		want string
	}{
		{"pointer", func(a *core.App) { a.MustResource[*settings]() }, "core: no resource of type *core_test.settings"},
		{"interface", func(a *core.App) { a.MustResource[io.Reader]() }, "core: no resource of type io.Reader"},
		{"named", func(a *core.App) { a.MustResource[meters]() }, "core: no resource of type core_test.meters"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			defer func() {
				if r := recover(); r != tt.want {
					t.Errorf("panic = %v, want %q", r, tt.want)
				}
			}()
			tt.call(core.NewApp())
		})
	}
}

func TestZeroAppResources(t *testing.T) {
	var app core.App
	if app.RemoveResource[int]() {
		t.Error("RemoveResource on zero App = true")
	}
	app.SetResource(42)
	if got := app.MustResource[int](); got != 42 {
		t.Errorf("MustResource[int]() = %d, want 42", got)
	}
}
