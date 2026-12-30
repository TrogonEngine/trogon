package runtimeplay

import (
	"cmp"
	"errors"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/core/contracts/agent"
	"github.com/trogonengine/trogon/core/contracts/perf"
	"github.com/trogonengine/trogon/diagnostics/sceneprofile"
)

// ProfileResult describes a page of a scene measurement.
type ProfileResult struct {
	Startup    *Startup                `json:"startup,omitempty"`
	Diagnosis  *perf.Diagnosis         `json:"diagnosis,omitempty"`
	Scene      string                  `json:"scene"`
	Scope      string                  `json:"scope"`
	Tick       uint64                  `json:"tick"`
	RAM        uint64                  `json:"scene_ram_bytes"`
	Change     *int64                  `json:"ram_change_bytes,omitempty"`
	GPU        uint64                  `json:"gpu_upload_bytes"`
	VRAM       *uint64                 `json:"device_vram_bytes,omitempty"`
	VRAMBudget uint64                  `json:"device_vram_budget_bytes,omitempty"`
	Triangles  int                     `json:"triangles"`
	Missing    int                     `json:"unloaded_assets"`
	Count      int                     `json:"object_count"`
	AssetCount int                     `json:"asset_count"`
	GroupBy    string                  `json:"group_by"`
	Assets     []sceneprofile.Resource `json:"assets,omitzero"`
	Matches    int                     `json:"matches"`
	Next       int                     `json:"next_offset,omitempty"`
	Objects    []sceneprofile.Object   `json:"objects,omitzero"`
	Note       string                  `json:"note"`
}

// CheckProfile rejects invalid queries before inspecting a scene.
func CheckProfile(q agent.PlayProfileParams) error {
	if q.Limit < 0 || q.Limit > 50 || q.Offset < 0 || len([]rune(q.Query)) > 128 || len(q.Object) > 36 || q.Baseline > 1<<63-1 || q.SampleTicks < 0 || q.SampleTicks > 600 {
		return errors.New("use limit 1–50, a nonnegative offset, query up to 128 characters and at most 600 sample ticks")
	}
	switch q.GroupBy {
	case "asset":
		if q.Object != "" {
			return errors.New("use object grouping to inspect a single object")
		}
		switch q.Sort {
		case "", "ram", "gpu", "owners":
			return nil
		}
		return errors.New("sort assets by ram, gpu or owners")
	case "", "object":
	default:
		return errors.New("group by object or asset")
	}
	switch q.Sort {
	case "", "ram", "gpu", "triangles", "components", "logic":
		return nil
	}
	return errors.New("sort by ram, gpu, triangles, components or logic")
}

func (out *ProfileResult) page(count int, q agent.PlayProfileParams) (int, int) {
	out.Matches = count
	limit := q.Limit
	if limit == 0 {
		limit = 10
	}
	first := min(count, q.Offset)
	last := first + min(count-first, limit)
	if last < count {
		out.Next = last
	}
	return first, last
}

// RankProfile pages a measured snapshot. It takes ownership of the snapshot.
func RankProfile(scene, scope string, tick uint64, report sceneprofile.Snapshot, q agent.PlayProfileParams, match func(string, string) bool) (ProfileResult, error) {
	if err := CheckProfile(q); err != nil {
		return ProfileResult{}, err
	}
	objects := report.Objects
	out := ProfileResult{Scene: scene, Scope: scope, Tick: tick, RAM: report.SceneRAM, GPU: report.UploadBytes, Triangles: report.Triangles, Missing: report.MissingAssets, Count: len(objects), Objects: []sceneprofile.Object{}, Note: "RAM and uploads are estimates. Shared payloads are divided across objects. Unloaded assets are excluded."}
	if q.Baseline > 0 {
		delta := int64(out.RAM) - int64(q.Baseline)
		out.Change = &delta
	}
	out.GroupBy, out.AssetCount = "object", len(report.Assets)
	if q.GroupBy == "asset" {
		out.GroupBy = "asset"
		out.Objects = nil
		out.Note = "Each asset shows its full estimated size once. Missing assets have unknown costs. Query objects by asset ID to find owners."
		items := report.Assets
		if items == nil {
			items = []sceneprofile.Resource{}
		}
		if q.Query != "" {
			items = slices.DeleteFunc(items, func(a sceneprofile.Resource) bool { return !match(q.Query, a.Name+" "+a.Asset) })
		}
		sceneprofile.SortAssets(items, q.Sort)
		first, last := out.page(len(items), q)
		out.Assets = items[first:last]
		return out, nil
	}
	var matches []*sceneprofile.Object
	for i := range objects {
		o := &objects[i]
		if (q.Object == "" || strings.EqualFold(q.Object, o.ID.String())) && (q.Query == "" || match(q.Query, o.SearchText())) {
			matches = append(matches, o)
		}
	}
	if q.Object != "" && len(matches) == 0 {
		return ProfileResult{}, errors.New("object not found in this scene")
	}
	slices.SortFunc(matches, func(a, b *sceneprofile.Object) int { return sceneprofile.Compare(a, b, q.Sort, false) })
	first, last := out.page(len(matches), q)
	for _, match := range matches[first:last] {
		o := *match

		if q.Object == "" {
			o.Resources, o.Components = nil, nil
		} else if len(o.Resources) > 64 {
			slices.SortStableFunc(o.Resources, func(a, b sceneprofile.Resource) int { return cmp.Compare(b.RAM, a.RAM) })
			o.Resources = o.Resources[:64]
			out.Note += " Showing the 64 largest resources."
		}
		out.Objects = append(out.Objects, o)
	}
	return out, nil
}
