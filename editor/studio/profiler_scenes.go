package studio

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/trogonengine/trogon/core/contracts/world"
)

// Use the in-memory document, including unsaved edits. Never open files or
// request missing assets just to estimate another tab's cost.
func profileNodes(st world.Store) []node {
	nodes := make([]node, 0, st.Len())
	for i := range st.Len() {
		h := st.At(i)
		if !st.Has(h, world.TransformComponentID) {
			continue
		}
		id := st.ID(h)
		nodes = append(nodes, node{id: id, name: nameOf(st, id), mesh: authoredMesh(st, h)})
	}
	return nodes
}

func (r *usageReport) summarize() {
	// Reassemble each asset's shares, including rounding remainders.
	// Summing full payloads per object would inflate the scene total.
	index := make(map[string]int)
	r.Assets = nil
	r.SceneRAM, r.UploadBytes, r.Triangles, r.MissingAssets = 0, 0, 0, 0
	for i := range r.Objects {
		o := &r.Objects[i]
		r.SceneRAM += o.RAM
		r.UploadBytes += o.GPU
		r.Triangles += o.Triangles
		for _, a := range o.Resources {
			if a.Asset == "" {
				continue
			}
			if j, found := index[a.Asset]; found {
				r.Assets[j].RAM += a.RAM
				r.Assets[j].GPU += a.GPU
				continue
			}
			index[a.Asset] = len(r.Assets)
			r.Assets = append(r.Assets, a)
			if a.Missing {
				r.MissingAssets++
			}
		}
	}
}

func sortProfileAssets(items []profileItem, key string) {
	slices.SortFunc(items, func(a, b profileItem) int {
		var d int
		switch key {
		case "name":
			d = cmp.Compare(a.Name, b.Name)
		case "gpu":
			d = cmp.Compare(b.GPU, a.GPU)
		case "owners":
			d = cmp.Compare(b.Owners, a.Owners)
		}
		return cmp.Or(d, cmp.Compare(b.RAM, a.RAM), cmp.Compare(a.Name, b.Name), cmp.Compare(a.Asset, b.Asset))
	})
}

func (v *profilerPanel) scenes(e *studio) {
	back := func() { e.showSheet(v.sheet) }
	s := &sheet{name: "profiler-scenes", title: "Compare scenes", width: 870, back: back, dismiss: back, ask: "Find a scene", minRows: 7, rowHeight: 42,
		note: "Each tab counts its own loaded assets. Select a scene to open its profiler.",
		foot: []popupItem{{action{label: "Back", key: "Esc"}, back}}}
	type tabCost struct {
		row   sheetRow
		bytes uint64
	}
	var tabs []tabCost
	for _, scene := range e.open {
		active := scene == e.scene
		var r usageReport
		if active {
			r = v.sample.report
		} else {
			st, ok := world.StoreOf(scene.Document.World())
			if !ok {
				continue
			}
			r.Objects = measureObjects(st, profileNodes(st), e.view.meshes.reg)
			r.summarize()
		}
		name := scene.Path
		label := name
		if scene.Document.Dirty() {
			label += " *"
		}
		note := fmt.Sprintf("%s %d    ·    RAM %s    ·    GPU %s", e.say("Objects"), len(r.Objects), fileSize(int64(r.SceneRAM)), fileSize(int64(r.UploadBytes)))
		if r.MissingAssets > 0 {
			note += fmt.Sprintf("    ·    %s %d", e.say("Unloaded assets"), r.MissingAssets)
		}
		row := sheetRow{id: name, label: label, icon: "scene-file", raw: true, mark: active, note: note, do: func() {
			if active {
				back()
				return
			}
			if err := e.openScene(name); err != nil {
				s.problem = sentence(err)
				return
			}
			e.openProfiler()
		}}
		// Keep the memory totals readable even while Play prevents a switch.
		row.dim = !active && e.canSwitchScene() != nil
		tabs = append(tabs, tabCost{row, r.SceneRAM})
	}
	slices.SortStableFunc(tabs, func(a, b tabCost) int { return cmp.Compare(b.bytes, a.bytes) })
	s.rows = func(q string) []sheetRow {
		var out []sheetRow
		for _, tab := range tabs {
			if matches(q, tab.row.id) {
				out = append(out, tab.row)
			}
		}
		return out
	}
	e.showSheet(s)
}
