package studio

import (
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
)

type pluginChoice struct {
	core.BasePlugin
	id           string
	wants, gives []core.Capability
}

func (p pluginChoice) ID() string                  { return p.id }
func (p pluginChoice) Requires() []core.Capability { return p.wants }
func (p pluginChoice) Provides() []core.Capability { return p.gives }

func TestOptionalPluginsCheckedRestart(t *testing.T) {
	e, click := projectPanel(t)
	cap := []core.Capability{"example.storage"}
	e.optional = []core.Plugin{pluginChoice{id: "storage", gives: cap}, pluginChoice{id: "browser", wants: cap}}
	click("project")
	click("settings/settings")
	click("project/plugin/storage/add")
	click("project/apply")
	if !e.draft.failed || !strings.Contains(e.draft.message, "example.storage") {
		t.Fatal(e.draft.message)
	}
	f, err := project.ReadSettings(e.root)
	if err != nil || len(f.Values.DisabledPlugins) != 0 {
		t.Fatal("invalid selection reached disk", err)
	}
	click("project/plugin/browser/add")
	if len(e.projectChanges()) != 2 {
		t.Fatal("changes missing")
	}
	click("project/apply")
	f, err = project.ReadSettings(e.root)
	if err != nil || !slices.Equal(f.Values.DisabledPlugins, []string{"browser", "storage"}) {
		t.Fatal(err, f)
	}
	if selected, err := e.composePlugins(f.Values.DisabledPlugins); err != nil || len(selected) != 0 {
		t.Fatal(selected, err)
	}
	click("project")
	click("settings/settings")
	click("project/plugin/storage/minus")
	click("project/review")
	click("project/revert/plugin/storage")
	if len(e.projectChanges()) != 0 {
		t.Fatal("revert did not restore settings")
	}
	click("project/back")
	click("settings/settings")
	click("project/plugin/storage/minus")
	click("project/plugin/browser/minus")
	click("project/apply")
	f, err = project.ReadSettings(e.root)
	if err != nil {
		t.Fatal(err)
	}
	if selected, err := e.composePlugins(f.Values.DisabledPlugins); err != nil || len(selected) != 2 {
		t.Fatal(selected, err)
	}
}

func TestRequiredPluginsCannotBeDisabled(t *testing.T) {
	e := studio{required: []core.Plugin{pluginChoice{id: "required"}}}
	plugins, err := e.composePlugins([]string{"missing", "required"})
	if err != nil || len(plugins) != 1 {
		t.Fatal(plugins, err)
	}
	e.optional = e.required
	if _, err := e.composePlugins([]string{"required"}); err == nil {
		t.Fatal("accepted duplicate")
	}
}
