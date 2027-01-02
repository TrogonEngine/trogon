package studio

import (
	"strconv"

	"github.com/trogonengine/trogon/foundation/diagnostics/sceneprofile"
)

func heapRows(e *studio, h sceneprofile.HeapBlocks) []sheetRow {
	if !sceneprofile.HeapBlocksEnabled {
		return nil
	}
	rows := []sheetRow{
		{heading: true, label: "Go allocator · experimental"},
		{label: "Referenced blocks", note: strconv.Itoa(h.Count)},
		{label: "Whole blocks", note: e.profileMB(h.Bytes)},
		{label: "Blocks containing components", note: e.profileMB(h.ComponentBytes)},
		{label: "Blocks shared across objects", note: e.profileMB(h.SharedBytes)},
	}
	if h.MayPackBytes > 0 {
		rows = append(rows, sheetRow{label: "Blocks that may pack tiny values", note: e.profileMB(h.MayPackBytes)})
	}
	if h.UnresolvedRefs > 0 {
		rows = append(rows, sheetRow{label: "References without a Go heap block", note: strconv.Itoa(h.UnresolvedRefs)})
	}
	return append(rows, textRows(e.say("Includes whole backing blocks, even for a slice or a component in a pool. Shared blocks count once per scene. Physical RAM is measured separately for the process."))...)
}
