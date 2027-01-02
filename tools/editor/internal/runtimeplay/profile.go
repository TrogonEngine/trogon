package runtimeplay

import (
	"cmp"
	"errors"
	"slices"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/allocs"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/perf"
	"github.com/trogonengine/trogon/foundation/diagnostics/sceneprofile"
)

// ProfileResult describes a page of a scene measurement.
type ProfileResult struct {
	sceneprofile.Storage
	Sample
	Game         *ProcessUsage           `json:"game_process,omitempty"`
	BaselineID   string                  `json:"baseline_id,omitempty"`
	BaselineTick *uint64                 `json:"baseline_tick,omitempty"`
	Changes      *sceneprofile.Changes   `json:"changes,omitempty"`
	Startup      *Startup                `json:"startup,omitempty"`
	Diagnosis    *perf.Diagnosis         `json:"diagnosis,omitempty"`
	Scene        string                  `json:"scene"`
	Scope        string                  `json:"scope"`
	Tick         uint64                  `json:"tick"`
	RAM          uint64                  `json:"scene_ram_bytes"`
	Change       *int64                  `json:"ram_change_bytes,omitempty"`
	GPU          uint64                  `json:"gpu_upload_bytes"`
	VRAM         *uint64                 `json:"device_vram_bytes,omitempty"`
	VRAMBudget   uint64                  `json:"device_vram_budget_bytes,omitempty"`
	RayTracing   *RayTracing             `json:"ray_tracing,omitempty"`
	Triangles    int                     `json:"triangles"`
	Missing      int                     `json:"unloaded_assets"`
	Count        int                     `json:"object_count"`
	AssetCount   int                     `json:"asset_count"`
	GroupBy      string                  `json:"group_by"`
	Assets       []sceneprofile.Resource `json:"assets,omitzero"`
	Matches      int                     `json:"matches"`
	Next         int                     `json:"next_offset,omitempty"`
	Objects      []sceneprofile.Object   `json:"objects,omitzero"`
	Note         string                  `json:"note"`
}

// RayTracing pairs the current preference with what the renderer selected
// for its last frame. Paused simulation ticks and render frames can differ.
type RayTracing struct {
	Frame             uint64 `json:"frame"`
	HardwareRequested bool   `json:"hardware_requested"`
	PipelinePending   bool   `json:"pipeline_pending,omitempty"`
	Traversal         string `json:"traversal"`
}

// ReadRayTracing leaves the field absent until a renderer can report a frame.
func ReadRayTracing(renderer any, frame uint64) *RayTracing {
	r, ok := renderer.(interface {
		GraphicsFeatures() (bool, bool, bool)
		RayTracingActive() bool
		HardwareRayQueriesActive() bool
	})
	if !ok || frame == 0 {
		return nil
	}
	requested, _, _ := r.GraphicsFeatures()
	mode := "off"
	if r.HardwareRayQueriesActive() {
		mode = "hardware"
	} else if r.RayTracingActive() {
		mode = "compute"
	}
	rt := &RayTracing{Frame: frame, HardwareRequested: requested, Traversal: mode}
	if q, ok := renderer.(interface{ RayPipelinePending() bool }); ok {
		rt.PipelinePending = q.RayPipelinePending()
	}
	return rt
}

// CheckProfile rejects invalid queries before inspecting a scene.
func CheckProfile(q agent.PlayProfileParams) error {
	if q.Sort == "allocated" && !allocs.Enabled {
		return errors.New("allocation tracking requires a Trogon Go build with -tags=trogonruntime")
	}
	if q.Limit < 0 || q.Limit > 50 || q.Offset < 0 || len([]rune(q.Query)) > 128 || len(q.Object) > 36 || q.Baseline > 1<<63-1 || q.SampleTicks < 0 || q.SampleTicks > 600 {
		return errors.New("use limit 1–50, a nonnegative offset, query up to 128 characters and at most 600 sample ticks")
	}
	if q.BaselineID != "" {
		if q.Baseline > 0 || q.SampleTicks != 0 {
			return errors.New("use baseline_id separately from baseline_ram_bytes and sample_ticks")
		}
		if q.BaselineID != "capture" && len(q.BaselineID) != 36 {
			return errors.New("use capture or the baseline_id of a previous profile")
		}
	}
	if q.Sort == "growth" && (q.BaselineID == "" || q.BaselineID == "capture") {
		return errors.New("sort by growth requires a previously captured baseline_id")
	}
	if EngineQuery(q) {
		if q.BaselineID != "" || q.Baseline != 0 || q.SampleTicks != 0 || q.Object != "" {
			return errors.New("system and frame reports do not take object, baseline or sampling options")
		}
		if q.GroupBy == "system" {
			switch q.Sort {
			case "", "total", "p95", "p99", "peak", "worst", "allocated":
				return nil
			}
			return errors.New("sort systems by total, p95, p99, peak, worst or allocated")
		}
		switch q.Sort {
		case "", "latest", "work", "period", "alloc":
			return nil
		}
		return errors.New("sort frames by latest, work, period or alloc")
	}
	switch q.GroupBy {
	case "asset":
		if q.Object != "" {
			return errors.New("use object grouping to inspect a single object")
		}
		switch q.Sort {
		case "", "ram", "growth", "gpu", "owners":
			return nil
		}
		return errors.New("sort assets by ram, growth, gpu or owners")
	case "", "object":
	default:
		return errors.New("group by object, asset, system or frame")
	}
	switch q.Sort {
	case "blocks":
		if !sceneprofile.HeapBlocksEnabled {
			return errors.New("sorting by blocks requires a player or Studio built with Trogon Go and the trogonheap tag")
		}
		return nil
	case "", "ram", "exclusive", "shared", "growth", "gpu", "triangles", "components", "logic", "allocated":
		return nil
	}
	return errors.New("sort by ram, exclusive, shared, growth, gpu, triangles, components, logic or allocated, or blocks with Trogon Go")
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

// ProfileBaseline holds one optional reference per host. Its ID changes
// on every capture so two readers can never silently compare different
// samples. Clear it on a scene change or rewind, including a same-path reload.
type ProfileBaseline struct {
	id, scene, scope string
	tick             uint64
	sizes            sceneprofile.Baseline
}

// RankProfile takes ownership of the snapshot. Capture all rows before
// filtering, and only replace the reference after a successful request.
func (b *ProfileBaseline) RankProfile(scene, scope string, tick uint64, report sceneprofile.Snapshot, q agent.PlayProfileParams, match func(string, string) bool) (ProfileResult, error) {
	if err := CheckProfile(q); err != nil {
		return ProfileResult{}, err
	}
	if EngineQuery(q) {
		return ProfileResult{}, errors.New("system and frame reports require a running host")
	}
	var saved sceneprofile.Baseline
	var changes *sceneprofile.Changes
	switch q.BaselineID {
	case "":
	case "capture":
		saved = report.Baseline()
	default:
		if b.id != q.BaselineID || b.scene != scene || b.scope != scope || tick < b.tick {
			return ProfileResult{}, errors.New("profile baseline expired. Capture a new baseline in the current scene")
		}
		diff := report.Compare(b.sizes)
		changes = &diff
	}
	out, err := pageProfile(scene, scope, tick, report, q, match)
	if err != nil || q.BaselineID == "" {
		return out, err
	}
	if q.BaselineID == "capture" {
		*b = ProfileBaseline{id: uuid.NewV4().String(), scene: scene, scope: scope, tick: tick, sizes: saved}
	} else {
		delta := int64(out.RAM) - int64(changes.PreviousRAM)
		out.Change, out.Changes = &delta, changes
		out.Note += " Changes cover the whole scene. Unchanged deltas are omitted. Sum exclusive changes, subtract removed exclusive bytes and add the shared change for the scene delta."
	}
	at := b.tick
	out.BaselineID, out.BaselineTick = b.id, &at
	return out, nil
}

func pageProfile(scene, scope string, tick uint64, report sceneprofile.Snapshot, q agent.PlayProfileParams, match func(string, string) bool) (ProfileResult, error) {
	objects := report.Objects
	out := ProfileResult{
		Storage: report.Storage, Scene: scene, Scope: scope, Tick: tick, RAM: report.SceneRAM,
		GPU: report.UploadBytes, Triangles: report.Triangles, Missing: report.MissingAssets,
		Count: len(objects), Objects: []sceneprofile.Object{},
		Note: "Each row includes all referenced data. Add the objects' exclusive bytes to scene_shared_ram_bytes for the total. Missing assets and opaque data are excluded. Upload is source data. MB fields use 1000000 bytes per MB. RSS and VRAM are separate.",
	}
	if sceneprofile.HeapBlocksEnabled {
		out.Note += " Go heap blocks count whole allocator slots reached by the scan, once per scene and once per referencing object. Pools may contain other data."
	}
	if q.Baseline > 0 {
		delta := int64(out.RAM) - int64(q.Baseline)
		out.Change = &delta
	}
	out.GroupBy, out.AssetCount = "object", len(report.Assets)
	if q.GroupBy == "asset" {
		out.GroupBy = "asset"
		out.Objects = nil
		out.Note = "Each asset shows its referenced storage. Overlaps count once in scene_asset_bytes. Missing or partial rows exclude unknown data. Query objects by asset ID to find owners."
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
