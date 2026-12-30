package studio

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/trogonengine/trogon/core/contracts/perf"
	"github.com/trogonengine/trogon/diagnostics"
)

// Native profiles stay out of the scene JSON and shared runtime history.
func (e *studio) addCaptureAction(parent *sheet) {
	recorder, ok := e.performance.(*diagnostics.Plugin)
	if !ok {
		return
	}
	parent.foot = append(parent.foot, popupItem{action{label: "CPU and heap"}, func() {
		back := func() { e.showSheet(parent) }
		s := &sheet{name: "profiler-capture", title: "Studio CPU and heap", note: "Profiles include the whole Studio process and may contain local paths.", width: 800, readOnly: true, back: back, dismiss: back}
		capture := recorder.LatestCapture()
		var rows []sheetRow
		s.rows = func(string) []sheetRow { return rows }
		refresh := func() {
			rows = []sheetRow{
				{label: "CPU samples", note: "cpu.pprof"},
				{label: "Heap snapshots", note: "before.pprof   /   after.pprof"},
				{label: "Allocation counters", note: "process.json"},
			}
			if recorder.Config().MeasureSystems {
				rows = append(rows, sheetRow{label: "Engine systems", note: "systems.json"})
			}
			rows = append(rows, textRows(e.say("Recording runs in the background. Heap snapshots trigger garbage collection and can briefly pause the editor."))...)
			busy := false
			if capture != nil {
				done, err := capture.Result()
				busy = !done
				rows = append(rows, sheetRow{heading: true, label: "Last recording"}, sheetRow{raw: true, label: capture.Dir})
				if err != nil {
					rows = append(rows, sheetRow{raw: true, label: sentence(err), icon: "warning"})
				} else if busy {
					rows = append(rows, sheetRow{label: "Recording"})
				} else if c, ok := capture.Totals(); ok {
					if c.Omitted > 0 {
						rows = append(rows, sheetRow{label: "Frames omitted at recording limit", note: strconv.Itoa(c.Omitted), icon: "warning"})
					}
					rows = append(rows, sheetRow{label: "Heap sampling interval", note: fmt.Sprintf("%d B", c.SampleRate)})
					rows = append(rows,
						sheetRow{label: "Sample duration", note: fmt.Sprintf("%.2f s", c.Duration.Seconds())},
						sheetRow{label: "Allocated during capture", note: fmt.Sprintf("%s   ·   %d B", fileSize(int64(c.AllocBytes)), c.AllocBytes)},
						sheetRow{label: "Allocations / frees", note: fmt.Sprintf("%d / %d", c.Mallocs, c.Frees)},
						sheetRow{label: "GC cycles", note: strconv.FormatUint(uint64(c.Collections), 10)},
						sheetRow{label: "Total GC pause", note: usageTime(int64(c.Pauses))})
				}
			}
			s.foot = []popupItem{
				{action{label: "Record 10 seconds", primary: true, off: busy}, func() {
					root, err := os.UserCacheDir()
					if err != nil {
						s.problem = sentence(err)
						return
					}
					_, err = recorder.Record(filepath.Join(root, "trogon", "profiles"), 10*time.Second)
					if err != nil {
						s.problem = sentence(err)
						return
					}
					e.closeSheet()
					e.status = "Recording Studio CPU and heap for 10 seconds"
				}},
				{action{label: "Back", key: "Esc"}, back},
			}
			if capture != nil {
				s.foot = append(s.foot, popupItem{action{label: "Copy folder path", off: e.win == nil}, func() {
					if err := e.win.ClipboardWrite(capture.Dir); err != nil {
						s.problem = sentence(err)
						return
					}
					s.foot[2].icon = "check"
				}})
				if visits := capture.Visits(); len(visits) > 0 {
					s.foot = append(s.foot, popupItem{action{label: "Recorded frames"}, func() { e.recordedVisits(s, visits) }})
				}
			}
		}
		refresh()
		if capture != nil && s.foot[0].off {
			s.animate = func(time.Time) bool {
				if done, _ := capture.Result(); !done {
					return false
				}
				s.animate = nil
				refresh()
				s.stale = true
				return true
			}
		}
		e.showSheet(s)
	}})
}

// The same scene may have been restarted several times in a recording.
func (e *studio) recordedVisits(parent *sheet, visits []*perf.SystemProfile) {
	show := func(s *sheet, v *perf.SystemProfile) {
		e.showSystemTimings(&usageReport{Diagnosis: &v.Diagnosis, Frames: v.Frames, Systems: v.Systems}, s, true)
	}
	if len(visits) == 1 {
		show(parent, visits[0])
		return
	}
	back := func() { e.showSheet(parent) }
	s := &sheet{name: "profiler-visits", title: "Recorded frames", back: back, dismiss: back, width: 800, foot: []popupItem{{action{label: "Back", key: "Esc"}, back}}}
	rows := make([]sheetRow, 0, len(visits))
	for i, v := range visits {
		d := v.Diagnosis
		rows = append(rows, sheetRow{raw: true, label: d.Scene, id: strconv.Itoa(i), note: fmt.Sprintf("#%d – #%d   ·   P95  %s", d.First, d.Last, durationText(d.Work.P95)), do: func() { show(s, v) }})
	}
	s.rows = func(string) []sheetRow { return rows }
	e.showSheet(s)
}
