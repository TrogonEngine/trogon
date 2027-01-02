package extension_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/extension"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project/launch"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project/module"
	"github.com/trogonengine/trogon/foundation/core"
)

type provider struct {
	core.BasePlugin
	page module.Page
}

func (p provider) ID() string                { return p.page.ID }
func (p provider) Build(app *core.App) error { return extension.Settings(app).Register(p.page) }

func TestSettingsRegistration(t *testing.T) {
	want := launch.RendererPages()
	slices.SortFunc(want, func(a, b module.Page) int { return strings.Compare(a.ID, b.ID) })
	for _, reverse := range []bool{false, true} {
		pages := launch.RendererPages()
		plugins := make([]core.Plugin, len(pages))
		for i, page := range pages {
			plugins[i] = provider{page: page}
		}
		if reverse {
			slices.Reverse(plugins)
		}
		a := core.NewApp(plugins...)
		if err := a.Start(); err != nil {
			t.Fatal(err)
		}
		register := extension.Settings(a)
		if err := register.Register(pages[0]); err == nil || !strings.Contains(err.Error(), pages[0].ID) {
			t.Fatal("duplicate not attributed", err)
		}
		pages[0].Fields[0].Options[0].Label = "edited"
		register.List()[1].Fields[0].ID = "broken"
		if !reflect.DeepEqual(register.List(), want) {
			t.Fatal("unstable or mutable registration")
		}
		if err := a.Shutdown(); err != nil {
			t.Fatal(err)
		}
	}
}
