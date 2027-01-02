package runtimeplay

import (
	"cmp"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/perf"
)

// EnginePage is separate from object profiles. It does not imply zero
// memory usage or require a scan of objects while investigating a hitch.
type EnginePage struct {
	Runtime   RuntimeUsage      `json:"go_runtime"`
	Scene     string            `json:"scene"`
	Scope     string            `json:"scope"`
	GroupBy   string            `json:"group_by"`
	Diagnosis perf.Diagnosis    `json:"diagnosis"`
	Systems   []perf.SystemCost `json:"systems,omitzero"`
	Frames    []perf.FrameWork  `json:"frames,omitzero"`
	Matches   int               `json:"matches"`
	Next      int               `json:"next_offset,omitempty"`
	Note      string            `json:"note"`
}

func EngineQuery(q agent.PlayProfileParams) bool {
	return q.GroupBy == "system" || q.GroupBy == "frame"
}

// EngineProfile only reads the current host. Each result identifies its
// frame range so a client can detect a moving window between pages.
func EngineProfile(source perf.Source, scene, scope string, q agent.PlayProfileParams, match func(string, string) bool) (EnginePage, error) {
	var out EnginePage
	if err := CheckProfile(q); err != nil {
		return out, err
	}
	if !EngineQuery(q) {
		return out, errors.New("group by system or frame")
	}
	var profile *perf.SystemProfile
	if src, ok := source.(perf.SystemSource); ok {
		profile = src.SystemProfile()
	}
	if profile == nil {
		return out, errors.New("system timings unavailable. Start the host with -diagnose")
	}
	if profile.Diagnosis.Scene != scene {
		return out, errors.New("waiting for frame data in the active scene")
	}
	out = EnginePage{Scene: scene, Scope: scope, GroupBy: q.GroupBy, Diagnosis: profile.Diagnosis, Runtime: readRuntimeUsage(),
		Note: "Elapsed nanoseconds in the current host. Parallel systems may overlap. Per-system percentiles use frames where the system ran. Frame allocations cover the whole process. The window moves between reads."}
	include := func(s perf.SystemTime, id string) bool {
		return q.Query == "" || match(q.Query, s.Name+" "+s.Plugin+" "+s.Stage+" "+id)
	}
	var page ProfileResult
	if !profile.Diagnosis.ExactAllocs {
		out.Note += " Allocation counts are approximate per frame."
	}
	if q.GroupBy == "system" {
		if out.Runtime.AllocationTracking {
			out.Note += " System allocations cover synchronous heap requests by that system's goroutine. Nested handler requests are included."
		}
		rows := slices.DeleteFunc(profile.Systems, func(s perf.SystemCost) bool { return !include(s.SystemTime, "") })
		key := func(s perf.SystemCost) time.Duration {
			switch q.Sort {
			case "p95":
				return s.PerFrame.P95
			case "p99":
				return s.PerFrame.P99
			case "peak":
				return s.Peak
			case "worst":
				return s.OnWorst
			}
			return s.Total
		}
		slices.SortFunc(rows, func(a, b perf.SystemCost) int {
			if q.Sort == "allocated" {
				return cmp.Or(cmp.Compare(b.AllocBytes, a.AllocBytes), cmp.Compare(a.Name, b.Name), cmp.Compare(a.Stage, b.Stage))
			}
			return cmp.Or(cmp.Compare(key(b), key(a)), cmp.Compare(a.Name, b.Name), cmp.Compare(a.Stage, b.Stage))
		})
		lo, hi := page.page(len(rows), q)
		out.Systems = rows[lo:hi]
	} else {
		rows := profile.Frames
		if q.Query != "" {
			rows = slices.DeleteFunc(rows, func(f perf.FrameWork) bool { return !include(f.Top, strconv.FormatUint(f.Frame, 10)) })
		}
		slices.SortFunc(rows, func(a, b perf.FrameWork) int {
			order := cmp.Compare(b.Frame, a.Frame)
			switch q.Sort {
			case "work":
				return cmp.Or(cmp.Compare(b.Work, a.Work), order)
			case "alloc":
				return cmp.Or(cmp.Compare(b.Bytes, a.Bytes), order)
			case "period":
				return cmp.Or(cmp.Compare(b.Period, a.Period), order)
			}
			return order
		})
		lo, hi := page.page(len(rows), q)
		out.Frames = rows[lo:hi]
	}
	out.Matches, out.Next = page.Matches, page.Next
	return out, nil
}
