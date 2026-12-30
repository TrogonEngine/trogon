package studio

import (
	"cmp"
	"fmt"
	"strconv"

	"github.com/trogonengine/trogon/editor/internal/runtimeplay"
)

// Standalone IDs can outlive their entities and need not refer to the open
// document. Keep these details read-only, linked to the measured scene.
func (e *studio) activityProfiles(s *sheet, l runtimeplay.Log, query string) []sheetRow {
	var rows []sheetRow
	detail := func(id, name, note, scene string, fields []sheetRow) sheetRow {
		return sheetRow{id: id, label: name, raw: true, note: note, icon: "cube", do: func() {
			back := func() { e.showSheet(s) }
			e.showSheet(&sheet{name: "agent-object", title: "Object usage", note: scene, width: 800, readOnly: true, back: back, dismiss: back,
				foot: []popupItem{{action{label: "Back", key: "Esc"}, back}},
				rows: func(string) []sheetRow { return fields }})
		}}
	}
	if m := l.Memory; m != nil {
		if query == "" {
			rows = append(rows, sheetRow{heading: true, label: "Memory warning snapshot"}, sheetRow{label: "Scene", note: fmt.Sprintf("%s  ·  #%d", m.Scene, m.Tick), dim: true})
			label, total := "Scene data", m.SceneRAM
			if m.RankBy == "gpu" {
				label, total = "Upload source data", m.Upload
			}
			rows = append(rows, sheetRow{label: label, note: profileBytes(total), dim: true})
			if m.PartialAssets > 0 {
				rows = append(rows, sheetRow{label: "Partially measured assets", note: strconv.Itoa(m.PartialAssets), dim: true})
			}
			if m.Missing > 0 {
				rows = append(rows, sheetRow{label: "Unloaded assets", note: strconv.Itoa(m.Missing), dim: true})
			}
		}
		for _, obj := range m.Top {
			id := obj.ID.String()
			if query != "" && !matches(query, obj.Name+" "+id+" "+m.Scene) {
				continue
			}
			note := e.say("Data") + " " + fileSize(int64(obj.RAM))
			if m.RankBy == "gpu" {
				note = e.say("Upload") + " " + fileSize(int64(obj.GPU))
			}
			fields := []sheetRow{{label: obj.Name, raw: true, note: id},
				{label: "Referenced data", note: profileBytes(obj.RAM)},
				{label: "Exclusive to this object", note: profileBytes(obj.ExclusiveRAM)},
				{label: "Shared with other objects", note: profileBytes(obj.SharedRAM)},
				{label: "Upload source data", note: profileBytes(obj.GPU)},
				{label: "Components", note: strconv.Itoa(obj.ComponentCount)},
				{label: "Triangles", note: strconv.Itoa(obj.Triangles)}}
			rows = append(rows, detail("memory-"+id, obj.Name, note, m.Scene, fields))
		}
		if a := m.Asset; a != nil && (query == "" || matches(query, a.Name+" "+a.Asset+" "+m.Scene)) {
			value := a.RAM
			if m.RankBy == "gpu" {
				value = a.GPU
			}
			rows = append(rows, sheetRow{label: "Largest resource", note: profileLabel(e, *a) + "  ·  " + fileSize(int64(value)), dim: true})
		}
	}
	if r := l.Logic; r != nil {
		if query == "" {
			title := "Logic sample"
			if r.Trigger == "diagnosis" {
				title = "Automatic logic sample"
			}
			rows = append(rows, sheetRow{heading: true, label: title}, sheetRow{label: "Scene", note: r.Scene, dim: true})
			message := fmt.Sprintf("%d / %d", r.Timed, r.Timed+uint64(max(0, r.Remaining)))
			if r.Remaining == 0 && r.AfterTick != nil {
				message += fmt.Sprintf("   ·   #%d → #%d", *r.AfterTick+1, *r.AfterTick+r.Timed)
			}
			rows = append(rows, sheetRow{label: "Play ticks sampled", note: message, dim: true})
			if r.CPU != nil {
				rows = append(rows, sheetRow{label: "Game CPU (one core = 100%)", note: fmt.Sprintf("%.1f%%", *r.CPU), dim: true})
			}
			if r.Timed > 0 && r.TickNS > 0 && r.Remaining == 0 {
				percent := 100 * float64(r.HandlerNS) / float64(r.TickNS)
				share := fmt.Sprintf("%.1f%%", percent)
				if percent > 0 && percent < 0.1 {
					share = "<0.1%"
				}
				value := usageTime(r.TickNS/int64(r.Timed)) + "   ·   " + share
				rows = append(rows, sheetRow{label: "Time per tick / graph and script share", note: value, dim: true})
			}
		}
		for _, h := range r.Top {
			id := h.ID.String()
			name := cmp.Or(h.Name, id)
			if query != "" && !matches(query, name+" "+id+" "+r.Scene) {
				continue
			}
			note := usageTime((h.LogicNS+h.ScriptNS)/int64(max(1, r.Timed))) + " / tick"
			fields := []sheetRow{{label: name, raw: true, note: id}, {label: "Logic / tick", note: note}}
			for _, item := range []struct {
				label       string
				calls       int
				total, peak int64
			}{
				{"Graph per update", h.LogicCalls, h.LogicNS, h.LogicPeakNS},
				{"Script per update", h.ScriptCalls, h.ScriptNS, h.ScriptPeakNS},
			} {
				if item.calls > 0 {
					fields = append(fields, sheetRow{label: item.label, note: usageTime(item.total/int64(item.calls)) + " × " + strconv.Itoa(item.calls)},
						sheetRow{label: "Peak", note: usageTime(item.peak)})
				}
			}
			rows = append(rows, detail("logic-"+id, name, note, r.Scene, fields))
		}
		if query == "" && r.Next != "" {
			rows = append(rows, textRows(e.say(r.Next))...)
		}
	}
	return rows
}
