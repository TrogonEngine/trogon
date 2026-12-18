package studio

import (
	"github.com/trogonengine/editor/project/launch"
	"github.com/trogonengine/editor/project/module"
	"github.com/trogonengine/village/campaign"
	"github.com/trogonengine/worlds/life"
	"testing"
)

func TestPinefordPanel(t *testing.T) {
	for mask := range 16 {
		e, click := projectPanel(t)
		e.modules = append([]module.Page{campaign.Page()}, launch.RendererPages()...)
		e.apply = nil
		click("project")
		click("settings/settings")
		click("project/modules")
		click("project/choose/Pineford campaign")
		for i, field := range campaign.Page().Fields {
			if mask&(1<<i) != 0 {
				// Cycle from Inherit to Off, then On.
				for range 2 {
					click("project/module/pineford.life/" + field.ID + "/add")
				}
			}
		}
		click("project/apply")
		if e.panelOpen {
			t.Fatal(e.draft.message)
		}
		got, err := campaign.Read(e.root, "")
		want := life.Options{Routines: mask&1 != 0, Roaming: mask&2 != 0, Errands: mask&4 != 0, PersistentDrops: mask&8 != 0}
		if err != nil || got != want {
			t.Fatal(mask, got, err)
		}
		t.Logf("Studio saved and player read %04b", mask)
	}
}
