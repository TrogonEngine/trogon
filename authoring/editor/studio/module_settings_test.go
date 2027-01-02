package studio

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project/launch"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project/module"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestModulePanelTargetsSearchReviewAndReset(t *testing.T) {
	e, click := projectPanel(t)
	e.modules = launch.RendererPages()
	// An embedded Studio can provide project settings with no preference writer.
	e.apply = nil
	click("project")
	click("settings/settings")
	const ceiling = "module/render.memory/ceiling_mib"
	const warm = "module/render.pipeline/prewarm"
	click("project/" + ceiling + "/choose")
	for _, r := range "128 MiB" {
		e.searchText(r)
	}
	e.execute(platform.KeyEnter, false)
	e.execute(platform.KeyDown, false)
	click("project/" + warm + "/add")
	click("project/target")
	click("project/choose/Linux")
	e.execute(platform.KeyF, true)
	for _, r := range "memory ceiling" {
		e.searchText(r)
	}
	click("project/" + ceiling + "/add")
	click("project/" + ceiling + "/add")
	e.execute(platform.KeyEscape, false)
	click("project/review")
	changes := e.projectChanges()
	if len(changes) != 3 {
		t.Fatalf("changes=%+v", changes)
	}
	click("project/revert/" + warm)
	click("project/back")
	click("project/modules")
	click("project/choose/GPU resources")
	click("settings/section-reset")
	if len(e.projectChanges()) != 1 || len(e.draft.values.Platforms) != 0 {
		t.Fatal("reset changed other layers")
	}
	click("project/" + ceiling + "/add")
	click("project/" + ceiling + "/add")
	click("project/apply")
	if e.panelOpen {
		t.Fatal("panel blocked", e.draft.message)
	}
	for target, want := range map[string]uint64{"linux": 16, "windows": 128} {
		_, r, err := launch.ConfigFor(e.shared.Values, target, nil)
		if err != nil || r.VRAMBudget != want<<20 || r.NoBackgroundPrewarm {
			t.Fatal(target, r, err)
		}
	}
	e.execute(platform.KeyPeriod, true)
	click("settings/settings")
	click("project/" + ceiling + "/inherit")
	click("project/cancel")
	if _, r, err := launch.ConfigFor(e.shared.Values, "windows", nil); err != nil || r.VRAMBudget != 128<<20 {
		t.Fatal("cancel leaked", r, err)
	}
}

func TestModulesSurviveRemovalAndCheckedSave(t *testing.T) {
	e, click := projectPanel(t)
	path := filepath.Join(e.root, project.SettingsFile)
	e.modules = launch.RendererPages()
	click("project")
	click("settings/settings")
	click("project/module/render.memory/ceiling_mib/add")
	click("project/module/render.memory/ceiling_mib/add")
	e.draft.values.Modules["future"] = json.RawMessage(`[{"data":123456789012345678901}]`)
	e.draft.values.Profiles = map[string]project.Profile{"Small": e.draft.values.Snapshot()}
	click("project/apply")
	e.modules = nil
	click("project")
	if got := e.draft.absentModules(e.draft.values.Modules); len(got) != 2 {
		t.Fatal(got)
	}
	savedModules := e.draft.values.Modules
	e.draft.values.Modules = nil
	removed := e.projectChanges()
	if len(removed) != 2 {
		t.Fatal("invisible data loss", removed)
	}
	for _, change := range removed {
		change.revert()
	}
	if len(e.projectChanges()) != 0 || !bytes.Equal(savedModules["future"], e.draft.values.Modules["future"]) {
		t.Fatal("missing provider revert")
	}
	click("project/name")
	e.searchText('X')
	click("project/apply")
	e.modules = launch.RendererPages()
	click("project")
	click("settings/settings")
	d := e.draft
	if d.values.Name != "X" || d.moduleRows(e.modules[0], "")[0].control.display() != "16 MiB" {
		t.Fatal("lost settings")
	}
	click("project/module/render.memory/ceiling_mib/add")
	if d.values.Profiles["Small"].Modules["render.memory"] == nil || len(e.projectChanges()) != 1 {
		t.Fatal("mutated profile")
	}
	old, err := os.ReadFile(path)
	if err != nil || bytes.Count(old, []byte("123456789012345678901")) != 2 {
		t.Fatal("lost opaque payload", err)
	}
	d.values.Platforms = map[string]module.Values{"darwin": {"render.memory": json.RawMessage(`{"frames":-3}`)}}
	click("project/apply")
	saved, _ := os.ReadFile(path)
	if !d.failed || !bytes.Equal(old, saved) {
		t.Fatal("invalid hidden target saved")
	}
	click("project/reload")
	click("project/module/render.memory/ceiling_mib/add")
	external := append(old, ' ')
	if err := os.WriteFile(path, external, 0600); err != nil {
		t.Fatal(err)
	}
	click("project/apply")
	saved, _ = os.ReadFile(path)
	if !d.failed || !strings.Contains(d.message, "changed on disk") || !bytes.Equal(saved, external) {
		t.Fatal("external edit lost", d.message)
	}
}

func TestModuleDependencyAndPaging(t *testing.T) {
	e, click := projectPanel(t)
	p := module.Page{ID: "sample", Label: "Sound", ApplyAt: "Play"}
	for i := range 7 {
		f := module.Field{ID: fmt.Sprintf("v%d", i), Label: fmt.Sprintf("Voice %d", i), Default: false, Options: []module.Option{{Value: false}, {Value: true}}}
		if i > 0 {
			f.Requires = "v0"
		}
		p.Fields = append(p.Fields, f)
	}
	e.modules = []module.Page{p}
	click("project")
	click("settings/settings")
	rows := e.draft.moduleRows(p, "")
	if !rows[6].disabled || rows[6].help != "Requires Voice 0" {
		t.Fatal(rows[6])
	}
	click("project/module/sample/v0/add")
	click("project/module/sample/v0/add")
	e.execute(platform.KeyTab, false)
	click("project/module/sample/v6/add")
	if len(e.projectChanges()) != 2 {
		t.Fatal("missing change on second page")
	}
	click("project/target")
	click("project/choose/Windows")
	if !e.draft.moduleRows(p, "windows")[0].disabled {
		t.Fatal("scope not enforced")
	}
	click("project/cancel")
}

func TestEffectiveBudgetDraft(t *testing.T) {
	d := projectDraft{values: project.DefaultSettings()}
	d.values.Rendering.BudgetMB = 32
	p := launch.RendererPages()[0]
	if err := d.setModule(p, "linux", "ceiling_mib", 64); err != nil {
		t.Fatal(err)
	}
	if got := d.moduleRows(p, "linux")[0].help; !strings.Contains(got, "Linux · Effective budget 32 MiB") {
		t.Fatal(got)
	}
}
