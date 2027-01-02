package studio

import (
	"bytes"
	"encoding/json"
	"image"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/internal/runtimeplay"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/perf"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/diagnostics/sceneprofile"
)

// No Request implementation: profiling must never load the asset being measured.
type profileRegistry struct {
	assets.Registry
	ids   map[assets.GUID]assets.Handle
	data  map[assets.Handle]assets.Asset
	reads int
}

func (r *profileRegistry) Lookup(g assets.GUID) (assets.Handle, bool) {
	h, ok := r.ids[g]
	return h, ok
}
func (r *profileRegistry) Get(h assets.Handle) (assets.Asset, bool) {
	r.reads++
	a, ok := r.data[h]
	return a, ok
}

func TestObjectProfilerShares(t *testing.T) {
	e := hierarchyStudio(t)
	mesh, mat, tex := uuid.NewV4(), uuid.NewV4(), uuid.NewV4()
	m := &assets.Material{Name: "Glass"}
	m.Textures[0].Texture = assets.GUID(tex)
	a := &assets.Mesh{Name: "Panel", Vertices: make([]byte, 137), Indices: make([]byte, 12), IndexFormat: assets.Index16, Materials: []assets.GUID{assets.GUID(mat)}}
	texture := &assets.Texture{Name: "Blue", Format: assets.TexRGBA8, Width: 4, Height: 4, Mips: [][]byte{make([]byte, 65)}}
	reg := &profileRegistry{ids: map[assets.GUID]assets.Handle{assets.GUID(mesh): 1, assets.GUID(mat): 2, assets.GUID(tex): 3}, data: map[assets.Handle]assets.Asset{1: a, 2: m, 3: texture}}
	baseline := measureObjects(e.store(), e.nodes, nil)
	for i := range 2 {
		// A material reached from the mesh and the object counts only once.
		e.nodes[i].mesh = gfx.MeshInstance{Mesh: mesh, Material: mat}
	}
	e.nodes[2].mesh.Mesh = uuid.NewV4()
	scan := measureObjects(e.store(), e.nodes, reg)
	got := scan.Objects
	if reg.reads != 3 {
		t.Fatalf("read shared data %d times", reg.reads)
	}
	var sum, upload uint64
	for i := range 2 {
		if len(got[i].Components) == 0 || got[i].RAM <= baseline.Objects[i].RAM || got[i].Triangles != 2 {
			t.Fatal(got[i])
		}
		count := 0
		for _, v := range got[i].Resources {
			if v.Asset != "" {
				count++
				if v.Owners != 2 {
					t.Fatal(v)
				}
			}
		}
		if count != 3 {
			t.Fatal("missing dependencies", got[i])
		}
		sum += got[i].RAM - baseline.Objects[i].RAM
		upload += got[i].GPU
	}
	texRAM := uint64(reflect.TypeFor[assets.Texture]().Size() + reflect.TypeFor[[]byte]().Size() + 65 + 4)
	want := uint64(reflect.TypeFor[assets.Mesh]().Size()+137+12+reflect.TypeFor[assets.GUID]().Size()+reflect.TypeFor[assets.Material]().Size()+5+5) + texRAM
	if scan.SceneRAM-baseline.SceneRAM != want || scan.SharedBytes-baseline.SharedBytes != want || scan.AssetBytes != want || scan.UploadBytes != uint64(a.GPUBytes()+65) {
		t.Fatal("scene duplicated or lost storage", scan)
	}
	if sum != 2*want || upload != 2*scan.UploadBytes {
		t.Fatalf("shared allocation inflated or lost: %d vs %d, upload %d", sum, 2*want, upload)
	}
	if !got[2].Resources[len(got[2].Resources)-1].Missing || got[2].RAM != baseline.Objects[2].RAM {
		t.Fatal("unloaded asset counted")
	}
	if !matches("blue panel", got[0].SearchText()) {
		t.Fatal("search should include nested assets")
	}
	if got[0].SharedRAM+got[1].SharedRAM != 2*want+baseline.Objects[0].SharedRAM+baseline.Objects[1].SharedRAM {
		t.Fatal("shared bytes counted as exclusive")
	}
	q := agent.PlayProfileParams{GroupBy: "asset", Limit: 1, Sort: "owners"}
	r, err := rankProfile(&runtimeplay.ProfileBaseline{}, e.scene.Path, "shared_play", 0, scan, nil, q)
	if err != nil || r.SharedBytes != scan.SharedBytes || r.AssetBytes != want || r.Missing != 1 || r.Matches != 4 || r.Next != 1 || len(r.Assets) != 1 || r.Assets[0].Owners != 2 {
		t.Fatal("asset ranking", r, err)
	}
	q.Query = tex.String()
	texPage, err := rankProfile(&runtimeplay.ProfileBaseline{}, e.scene.Path, "shared_play", 0, scan, nil, q)
	if err != nil || texPage.RAM != r.RAM || texPage.Matches != 1 || len(texPage.Assets) != 1 || texPage.Assets[0].RAM != texRAM || texPage.Assets[0].GPU != 65 {
		t.Fatal("full texture size", texPage, err)
	}
	users, err := rankProfile(&runtimeplay.ProfileBaseline{}, e.scene.Path, "shared_play", 0, scan, nil, agent.PlayProfileParams{Query: tex.String()})
	if err != nil || users.Matches != 2 || len(users.Objects) != 2 {
		t.Fatal("indirect owners", users, err)
	}
	writable(e)
	e.view.meshes.reg = reg
	e.openProfiler()
	clickField(t, e, "sheet/foot/Resources")
	for _, lang := range []int{langPortuguese, langEnglish} {
		e.prefs.Language = lang
		e.paint(image.Pt(960, 600))
		for _, b := range e.buttons {
			if !b.bounds.In(e.sheet.area) {
				t.Fatalf("%s out of panel %v: %v", b.name, e.sheet.area, b.bounds)
			}
		}
	}
	clickField(t, e, "sheet/profiler-resources/sort/3")
	typeSheet(e, "blue")
	if len(e.sheet.all) != 1 || e.sheet.all[0].id != tex.String() {
		t.Fatal("resource filter", sheetText(e))
	}
	e.sheetKey(platform.KeyEnter, false)
	e.paint(testSize)
	if e.sheet.name != "profiler" || len(e.sheet.all) != 2 || e.sheet.text != "" {
		t.Fatal("asset did not select users", sheetText(e))
	}
	clickField(t, e, "sheet/profiler/clear-resource")
	e.paint(testSize)
	if len(e.sheet.all) != len(got) {
		t.Fatal("clearing the resource filter did not restore all objects")
	}
	if reg.reads != 6 {
		t.Fatal("filtering should only read the snapshot", reg.reads)
	}

	// Dropping a reference changes exclusivity but the remaining
	// owner continues to reference the same number of bytes.
	e.nodes[1].mesh = gfx.MeshInstance{}
	clickField(t, e, "sheet/foot/New sample")
	e.paint(testSize)
	clickField(t, e, "sheet/profiler/sort/2")
	e.paint(testSize)
	if e.sheet.all[len(e.sheet.all)-1].id != e.nodes[1].id.String() {
		t.Fatal("growth order", sheetText(e))
	}
	clickField(t, e, "sheet/profiler/"+e.nodes[0].id.String())
	e.paint(testSize)
	for _, wantRow := range []sheetRow{{label: "Change in referenced data", note: "0 MB"}, {label: "Change in exclusive data", note: e.deltaMB(int64(want))}} {
		if !slices.ContainsFunc(e.sheet.all, func(row sheetRow) bool { return row.label == wantRow.label && row.note == wantRow.note }) {
			t.Fatal("remaining owner", sheetText(e))
		}
	}
	e.leaveSheet()
	clickField(t, e, "sheet/profiler/sort/2")
	e.paint(testSize)
	if e.sheet.all[0].id != e.nodes[1].id.String() {
		t.Fatal("reduction order", sheetText(e))
	}
	clickField(t, e, "sheet/profiler/"+e.nodes[1].id.String())
	e.paint(testSize)
	if !slices.ContainsFunc(e.sheet.all, func(row sheetRow) bool {
		return row.label == "Change in referenced data" && row.note == e.deltaMB(-int64(want))
	}) {
		t.Fatal(sheetText(e))
	}
	e.leaveSheet()
	clickField(t, e, "sheet/foot/Overview")
	e.paint(testSize)
	if !slices.ContainsFunc(e.sheet.all, func(row sheetRow) bool { return row.label == "Resource data change" && row.note == "0 MB" }) {
		t.Fatal(sheetText(e))
	}
	e.leaveSheet()
	clickField(t, e, "sheet/foot/Resources")
	clickField(t, e, "sheet/profiler-resources/sort/4")
	clickField(t, e, "sheet/profiler-resources/"+tex.String())
	e.nodes[0].mesh = gfx.MeshInstance{}
	clickField(t, e, "sheet/foot/New sample")
	e.paint(testSize)
	if len(e.sheet.all) != len(got) {
		t.Fatal("filter still refers to an absent resource", sheetText(e))
	}
}

func TestObjectProfilerNonSpatial(t *testing.T) {
	_, e := newGrove(t, nil)
	e.openProfiler()
	typeSheet(e, e.graph.host.String())
	if len(e.sheet.all) != 1 || e.sheet.all[0].label != "Grove" {
		t.Fatal("missing graph host", sheetText(e))
	}
	e.sheetKey(platform.KeyEnter, false)
	if !e.sheet.foot[1].off {
		t.Fatal("non-spatial host cannot be selected in the viewport")
	}
	session := NewPlaySession(e.root, "grove.scene", "3d")
	report, err := session.Profile(t.Context(), agent.PlayProfileParams{Query: "Grove", BaselineID: "capture"})
	if err != nil || report.RAM == 0 || report.Matches != 1 || report.Objects[0].Name != "Grove" {
		t.Fatal("missing graph in saved replay", report, err)
	}
	q := agent.PlayProfileParams{BaselineID: report.BaselineID, Sort: "growth"}
	again, err := session.Profile(t.Context(), q)
	if err != nil || again.Changes == nil || *again.Change != 0 {
		t.Fatal(again, err)
	}
	if _, err := session.Reset(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := session.Profile(t.Context(), q); err == nil {
		t.Fatal("reset kept old reference")
	}
}

func TestObjectProfilerPanel(t *testing.T) {
	e := hierarchyStudio(t)
	writable(e)
	before := docBytes(t, e)
	e.openMainMenu()
	clickField(t, e, "sheet/foot/Performance profiler")
	s := e.sheet
	if s == nil || s.name != "profiler" {
		t.Fatal("missing profiler")
	}
	for _, lang := range []int{langEnglish, langPortuguese} {
		e.prefs.Language = lang
		for _, size := range []image.Point{{960, 600}, {1440, 900}} {
			e.paint(size)
			for _, b := range e.buttons {
				if !b.bounds.In(s.area) {
					t.Fatalf("%s out of panel %v: %v", b.name, s.area, b.bounds)
				}
			}
		}
	}
	e.prefs.Language = langEnglish
	if !s.animate(time.Now().Add(2*time.Second)) || s.animate(time.Now().Add(3*time.Second)) {
		t.Fatal("sample did not stop")
	}
	clickField(t, e, "sheet/profiler/sort/5")
	typeSheet(e, "world.parent")
	if len(s.all) != 2 {
		t.Fatal("component filter", len(s.all))
	}
	first := s.all[0].id
	e.sheetKey(platform.KeyEnter, false)
	if e.sheet.name != "profiler-report" {
		t.Fatal("missing details")
	}
	e.sheetKey(platform.KeyEscape, false)
	if e.sheet != s || e.sheet.text != "world.parent" {
		t.Fatal("lost filter or selection")
	}
	clickField(t, e, "sheet/foot/New sample")
	if s.text != "world.parent" {
		t.Fatal("lost query on resampling")
	}
	clickField(t, e, "sheet/foot/Overview")
	e.sheetKey(platform.KeyEscape, false)
	clickField(t, e, "sheet/profiler/"+first)
	clickField(t, e, "sheet/foot/Show in scene")
	if e.sheet != nil || e.current().id.String() != first || !bytes.Equal(before, docBytes(t, e)) {
		t.Fatal("selection changed the document")
	}
}

func TestObjectProfilerPlayTiming(t *testing.T) {
	e, _, _ := logicStudio(t, false)
	logicCheck(t, os.Mkdir(filepath.Join(e.root, "scripts"), 0755))
	const file = "scripts/sampling.tmod"
	logicCheck(t, os.WriteFile(filepath.Join(e.root, file), []byte("func update(){x+=1}"), 0600))
	e.entityScripts()
	e.runRow(toolRow(t, e, file))
	before := docBytes(t, e)
	id := e.current().id
	e.execute(keyPlay, false)
	if e.play == nil || e.play.Scripts == nil {
		t.Fatal(e.status)
	}
	sample := newUsageSample(e)
	e.advance(3)
	sample.finish(e, time.Now())
	if e.play.Scripts.BeginProfile != nil || sample.report.Ticks != 3 {
		t.Fatal("failed to release observer")
	}
	found := false
	for _, o := range sample.report.Objects {
		if o.ID == id {
			found = true
			if o.ScriptCalls != 3 {
				t.Fatal("script calls", o.ScriptCalls)
			}
		}
	}
	if !found {
		t.Fatal("missing scripted object")
	}
	data, err := json.Marshal(sample.report)
	if err != nil || !strings.Contains(string(data), id.String()) {
		t.Fatal("missing stable ID", err)
	}
	e.openProfiler()
	e.closeSheet()
	if e.play.Scripts.BeginProfile != nil {
		t.Fatal("leaked observer on close")
	}
	e.execute(keyPlay, false)
	if !bytes.Equal(before, docBytes(t, e)) {
		t.Fatal("timing changed the scene")
	}
}

func TestObjectProfilerGraph(t *testing.T) {
	e, _, _ := logicStudio(t, true)
	e.execute(keyPlay, false)
	if e.play == nil || e.play.Graphs == nil {
		t.Fatal(e.status)
	}
	sample := newUsageSample(e)
	e.advance(2)
	sample.finish(e, time.Now())
	calls := 0
	for _, o := range sample.report.Objects {
		calls += o.LogicCalls
	}
	if e.play.Graphs.BeginProfile != nil || calls == 0 || calls != 2*e.play.Graphs.Count {
		t.Fatal("graph timing", calls)
	}
	e.execute(keyPlay, false)
}

func TestObjectProfilerScenes(t *testing.T) {
	e := hierarchyStudio(t)
	original := e.scene
	const other = "scenes/Castelo.scene"
	if err := project.CreateScene(e.root, other); err != nil {
		t.Fatal(err)
	}
	if err := e.openScene(other); err != nil {
		t.Fatal(err)
	}
	e.execute(platform.KeyN, true)
	if !e.scene.Document.Dirty() {
		t.Fatal("test needs unsaved edits")
	}
	active := e.scene
	before := docBytes(t, e)
	e.openProfiler()
	clickField(t, e, "sheet/foot/Compare scenes")
	if e.scene != active || !bytes.Equal(before, docBytes(t, e)) {
		t.Fatal("comparison changed the scene")
	}
	e.paint(image.Pt(960, 600))
	if len(e.sheet.all) != 2 || !strings.Contains(e.sheet.all[0].note, "Data") || !strings.Contains(e.sheet.all[1].note, "Data") {
		t.Fatal(sheetText(e))
	}
	clickField(t, e, "sheet/profiler-scenes/"+original.Path)
	if e.scene != original || e.sheet == nil || e.sheet.name != "profiler" || !active.Document.Dirty() {
		t.Fatal("scene switch discarded changes", e.status)
	}
}

type profileRenderer struct {
	graphicsControl
	stats                        gfx.RenderStats
	requested, tracing, hardware bool
}

func (p *profileRenderer) GraphicsFeatures() (bool, bool, bool) { return p.requested, false, false }
func (p *profileRenderer) RayTracingActive() bool               { return p.tracing }
func (p *profileRenderer) HardwareRayQueriesActive() bool       { return p.hardware }

type profileSource struct {
	perf.Source
	d perf.Diagnosis
}

func (s *profileSource) Stats() perf.Stats      { return perf.Stats{Diagnosis: s.d} }
func (s *profileSource) BeginScene(name string) { s.d = perf.Diagnosis{Status: "no_data", Scene: name} }

func TestStandaloneActivityTiming(t *testing.T) {
	cache := t.TempDir()
	for _, env := range []string{"XDG_CACHE_HOME", "HOME", "LOCALAPPDATA"} {
		t.Setenv(env, cache)
	}
	e := hierarchyStudio(t)
	m := runtimeplay.NewMonitor(e.root)
	m.Startup = &runtimeplay.Startup{Scene: "launch.scene", Status: "complete", FirstPresent: time.Second, ScenePresent: 2 * time.Second, WindowSetup: 750 * time.Millisecond}
	m.Diagnosis = &perf.Diagnosis{Scene: "current.scene", Status: "dropped_time", Frames: 20, DropFrames: 3, Dropped: 55 * time.Millisecond, DropSignal: "fps_limit", SignalFrames: 2,
		LargestDrop: perf.Drop{Signal: "after_draw", Frame: 12, Previous: 11, Lost: 30 * time.Millisecond, Period: 97 * time.Millisecond, Work: time.Millisecond, Outside: 96 * time.Millisecond,
			DropInput: perf.DropInput{Input: 97 * time.Millisecond, Accepted: 67 * time.Millisecond, Limit: 4, Scale: 1, Window: perf.WindowTiming{AfterDraw: 95 * time.Millisecond}}},
	}
	show := func() {
		t.Helper()
		if err := m.Save(); err != nil {
			t.Fatal(err)
		}
		e.showActivity(true, e.closeSheet)
		e.paint(testSize)
	}
	show()
	text := sheetText(e)
	for _, row := range e.sheet.all {
		text += "\n" + row.note
	}
	for _, token := range []string{"launch.scene", "current.scene", "First complete scene", "Previous frame", "#11", "Largest loss", "#12", "95.00 ms", "Window and device", "FPS limiter", "2 / 3", "Signal at largest loss"} {
		if !strings.Contains(text, token) {
			t.Fatal("missing", token, text)
		}
	}
	e.closeSheet()
	m.Startup = &runtimeplay.Startup{Scene: "empty.scene", Status: "waiting_for_view"}
	m.Diagnosis = &perf.Diagnosis{Scene: "empty.scene", Frames: 3, Status: "ok"}
	show()
	if text := sheetText(e); !strings.Contains(text, "active camera") || strings.Index(text, "active camera") > strings.Index(text, "Within budget") || strings.Contains(text, "First image") || strings.Contains(text, "Largest loss") {
		t.Fatal("misleading startup information", text)
	}
	e.closeSheet()
}

func TestObjectProfilerEngineDiagnosis(t *testing.T) {
	e := hierarchyStudio(t)
	source := &profileSource{}
	e.performance = source
	e.refresh(e.current().id)
	if source.d.Scene != e.scene.Path {
		t.Fatal("missing diagnosis scope")
	}
	source.d.Status = "recurring"
	source.d.Frames, source.d.OverBudget = 60, 10
	source.d.WorstStage = "Update"
	source.d.WorstFrame = 13
	source.d.StageTime = 24 * time.Millisecond
	sample := newUsageSample(e)
	sample.finish(e, time.Now())
	data, err := json.Marshal(sample.report)
	if err != nil || !strings.Contains(string(data), `"diagnosis":{`) || !strings.Contains(string(data), `"studio_process":{`) {
		t.Fatal("missing JSON diagnosis", err)
	}
	e.openProfiler()
	clickField(t, e, "sheet/foot/Overview")
	e.paint(testSize)
	if !strings.Contains(sheetText(e), "Repeated slow frames") {
		t.Fatal(sheetText(e))
	}
	e.closeSheet()
	source.d.Scene = "other.scene"
	if e.diagnosis() != nil {
		t.Fatal("reported stale scene data")
	}
}

func (p *profileRenderer) Stats() gfx.RenderStats { return p.stats }

func TestObjectProfilerRuntimeCounters(t *testing.T) {
	e, _, _ := logicStudio(t, true)
	e.execute(keyPlay, false)
	if e.play == nil {
		t.Fatal(e.status)
	}
	renderer := &profileRenderer{stats: gfx.RenderStats{Draws: 4, Frames: 8, Instances: 20, Memory: gfx.MemoryStats{Total: 512, Budget: 1024}}}
	e.graphics = renderer
	link := &runtimeLink{preview: e.play}
	e.runtimeMCP = link
	request := agent.PlayProfileParams{SampleTicks: 1}
	if _, err := e.profileRuntime(link, request); err != nil {
		t.Fatal(err)
	}
	if _, err := e.profileRuntime(link, request); err == nil {
		t.Fatal("overlapping sample replaced counters")
	}
	renderer.stats.Draws += 12
	renderer.stats.Frames += 3
	renderer.stats.Instances += 32
	logicCheck(t, e.play.Step())
	link.profileTick(e)
	renderer.stats.Frames++
	renderer.requested, renderer.tracing = true, true
	data, err := e.profileRuntime(link, agent.PlayProfileParams{GroupBy: "asset"})
	logicCheck(t, err)
	result := data.(profileResult)
	if rt := result.RayTracing; rt == nil || !rt.HardwareRequested || rt.Traversal != "compute" || rt.Frame != 12 {
		t.Fatal("missing compute fallback or wrong renderer frame", rt)
	}
	if result.Timed != 1 || result.VRAM == nil || *result.VRAM != 512 || result.VRAMBudget != 1024 || result.Frames == nil || *result.Frames != (frameCounts{Frames: 3, Draws: 12, Instances: 32}) {
		t.Fatal("wrong render interval", result)
	}
	renderer.hardware = true
	renderer.stats.Frames++
	saved, err := e.profileRuntime(link, agent.PlayProfileParams{BaselineID: "capture"})
	logicCheck(t, err)
	if rt := saved.(profileResult).RayTracing; rt == nil || rt.Traversal != "hardware" || rt.Frame != 13 || result.RayTracing.Traversal != "compute" {
		t.Fatal("expected a fresh native traversal snapshot", rt)
	}
	renderer.hardware, renderer.tracing = false, false
	comp := agent.PlayProfileParams{BaselineID: saved.(profileResult).BaselineID, Sort: "growth"}
	after, err := e.profileRuntime(link, comp)
	logicCheck(t, err)
	if rt := after.(profileResult).RayTracing; rt == nil || rt.Traversal != "off" || !rt.HardwareRequested {
		t.Fatal("hardware preference should not imply active tracing", rt)
	}
	if after.(profileResult).Changes == nil || *after.(profileResult).Change != 0 {
		t.Fatal(after)
	}
	e.playFlat = true
	flat, err := e.profileRuntime(link, agent.PlayProfileParams{})
	logicCheck(t, err)
	if flat.(profileResult).RayTracing != nil {
		t.Fatal("2D preview reported ray tracing from a different viewport")
	}
	e.playFlat = false
	link.stopProfiling()
	if _, err := e.profileRuntime(link, comp); err == nil {
		t.Fatal("retained profile after restore")
	}
	e.runtimeMCP = nil
	e.graphics = nil
	e.execute(keyPlay, false)
}

func TestObjectProfilerCountersAndComparison(t *testing.T) {
	e := hierarchyStudio(t)
	renderer := &profileRenderer{stats: gfx.RenderStats{Draws: 12, Frames: 7, Instances: 30, Memory: gfx.MemoryStats{Total: 1 << 20}}}
	e.graphics = renderer
	e.openProfiler()
	renderer.stats.Draws += 14
	renderer.stats.Frames += 2
	renderer.stats.Instances += 6
	e.sheet.animate(time.Now().Add(2 * time.Second))
	clickField(t, e, "sheet/foot/Overview")
	e.paint(testSize)
	check := func(name, value string) {
		t.Helper()
		for _, row := range e.sheet.all {
			if row.label == name && row.note == value {
				return
			}
		}
		t.Fatalf("missing %s %s", name, value)
	}
	check("Draw calls per frame", "7.0")
	check("Instances per frame", "3.0")
	check("Device VRAM", "1.048576 MB")
	e.leaveSheet()
	clickField(t, e, "sheet/foot/New sample")
	clickField(t, e, "sheet/foot/Overview")
	e.paint(testSize)
	check("Scene data change", "0 MB")
}

func TestObjectProfilerRanking(t *testing.T) {
	ids := []uuid.UUID{uuid.NewV4(), uuid.NewV4(), uuid.NewV4()}
	list := []sceneprofile.Object{{Name: "A", ID: ids[0], RAM: 10, GPU: 5}, {Name: "B", ID: ids[1], RAM: 20, GPU: 50}, {Name: "C", ID: ids[2], RAM: 25, GPU: 8}}
	q := agent.PlayProfileParams{Limit: 1, Offset: 1, Baseline: 60}
	r, err := rankProfile(&runtimeplay.ProfileBaseline{}, "example.scene", "shared_play", 8, sceneprofile.Snapshot{Objects: list, SceneRAM: 55}, nil, q)
	if err != nil || r.Matches != 3 || r.Next != 2 || len(r.Objects) != 1 || r.Objects[0].Name != "B" || r.Change == nil || *r.Change != -5 {
		t.Fatal(r, err)
	}
	q.Sort, q.Offset = "gpu", 0
	r, err = rankProfile(&runtimeplay.ProfileBaseline{}, "example.scene", "shared_play", 8, sceneprofile.Snapshot{Objects: list, SceneRAM: 55}, nil, q)
	if err != nil || len(r.Objects) != 1 || r.Objects[0].Name != "B" {
		t.Fatal(r, err)
	}
	for _, bad := range []agent.PlayProfileParams{{Limit: 51}, {SampleTicks: 601}, {Offset: -1}, {Sort: "bad"}, {GroupBy: "asset", Object: ids[0].String()}, {GroupBy: "asset", Sort: "triangles"}, {GroupBy: "scene"}, {Sort: "owners"}} {
		if runtimeplay.CheckProfile(bad) == nil {
			t.Fatal("invalid profile request", bad)
		}
	}
}

func TestStandaloneActivityProfiles(t *testing.T) {
	cache := t.TempDir()
	for _, env := range []string{"XDG_CACHE_HOME", "HOME", "LOCALAPPDATA"} {
		t.Setenv(env, cache)
	}
	e := hierarchyStudio(t)
	m := runtimeplay.NewMonitor(e.root)
	id := uuid.NewV4()
	after := uint64(20)
	percent := 140.0
	m.Logic = &runtimeplay.LogicReport{Scene: "level.scene", Sample: runtimeplay.Sample{AfterTick: &after, Timed: 60, Trigger: "diagnosis", CPU: &percent, TickNS: 12e9, HandlerNS: 6e6}, Count: 1,
		Top: []runtimeplay.Handler{{ID: id, Name: "Bridge", LogicCost: sceneprofile.LogicCost{ScriptCalls: 60, ScriptNS: 6e6, ScriptPeakNS: 1e6}}}}
	m.Memory = &runtimeplay.MemoryReport{Scene: "level.scene", Tick: 35, RankBy: "ram", SceneRAM: 10000, Top: []sceneprofile.Object{{Name: "Castle", ID: id, RAM: 10000, SharedRAM: 1000, ExclusiveRAM: 9000}},
		Asset: &sceneprofile.Resource{Asset: "texture", Name: "mesh · Door", RAM: 1000, Owners: 2}}
	if err := m.Save(); err != nil {
		t.Fatal(err)
	}
	e.showActivity(true, e.closeSheet)
	e.paint(testSize)
	if text := sheetText(e); !strings.Contains(text, "Automatic logic sample") || !strings.Contains(text, "Memory warning snapshot") {
		t.Fatal(text)
	}
	tinyShare := false
	for _, row := range e.sheet.all {
		if strings.Contains(row.note, "<0.1%") {
			tinyShare = true
		}
	}
	if !tinyShare {
		t.Fatal("small positive handler share rounded to zero")
	}
	typeSheet(e, "bridge")
	if len(e.sheet.all) != 1 || e.sheet.all[0].note != "100.0 µs / tick" {
		t.Fatal(sheetText(e))
	}
	clickField(t, e, "sheet/agent-activity/logic-"+id.String())
	e.paint(testSize)
	if e.sheet.name != "agent-object" || !strings.Contains(sheetText(e), "Script per update") || !strings.Contains(sheetText(e), "Peak") {
		t.Fatal(sheetText(e))
	}
	e.leaveSheet()
	if e.sheet.text != "bridge" {
		t.Fatal("lost activity filter")
	}
	e.editSheet(id.String())
	e.paint(testSize)
	if len(e.sheet.all) != 2 {
		t.Fatal(sheetText(e))
	}
	clickField(t, e, "sheet/agent-activity/memory-"+id.String())
	e.paint(testSize)
	if !strings.Contains(sheetText(e), "Shared with other objects") {
		t.Fatal(sheetText(e))
	}
	e.leaveSheet()
	e.editSheet("Door")
	e.paint(testSize)
	if !strings.Contains(sheetText(e), "Largest resource") {
		t.Fatal(sheetText(e))
	}
}

type profileTimeline struct {
	profileSource
	snapshot perf.SystemProfile
}

func (s *profileTimeline) SystemProfile() *perf.SystemProfile { return &s.snapshot }

func TestProfilerSystemExplorer(t *testing.T) {
	e := hierarchyStudio(t)
	src := &profileTimeline{}
	e.performance = src
	a, b := perf.SystemTime{Name: "game.physics", Stage: "FixedUpdate", Plugin: "physics", Calls: 2, Total: 8 * time.Millisecond}, perf.SystemTime{Name: "game.paint", Stage: "Render", Plugin: "draw", Calls: 1, Total: 6 * time.Millisecond}
	src.snapshot = perf.SystemProfile{
		Diagnosis: perf.Diagnosis{Scene: e.scene.Path, Frames: 2, Status: "ok", First: 1, Last: 2, Budget: 16 * time.Millisecond, WorstFrame: 2, WorstWork: b.Total, ExactAllocs: true},
		Frames:    []perf.FrameWork{{Frame: 1, Top: a, Work: a.Total / 2}, {Frame: 2, Top: b, Work: b.Total}},
		Systems:   []perf.SystemCost{{SystemTime: a, Frames: 2, Peak: a.Total / 2, PeakFrame: 1}, {SystemTime: b, Frames: 1, Peak: b.Total, PeakFrame: 2}},
	}
	e.openProfiler()
	clickField(t, e, "sheet/foot/Systems")
	e.paint(testSize)
	if e.sheet.name != "profiler-systems" || len(e.sheet.all) != 2 || e.sheet.all[0].label != a.Name {
		t.Fatal(sheetText(e))
	}
	clickField(t, e, "sheet/profiler-systems/sort/5")
	e.paint(testSize)
	if e.sheet.all[0].label != b.Name || src.snapshot.Systems[0].Name != a.Name {
		t.Fatal("sort mutated the source")
	}
	typeSheet(e, "FixedUpdate")
	if len(e.sheet.all) != 1 || e.sheet.all[0].label != a.Name {
		t.Fatal(sheetText(e))
	}
	clickField(t, e, "sheet/profiler-systems/1")
	e.paint(testSize)
	if !strings.Contains(sheetText(e), "Mean per call") || e.sheet.note != a.Name {
		t.Fatal(sheetText(e))
	}
	e.leaveSheet()
	clickField(t, e, "sheet/profiler-systems/frame/2")
	e.paint(testSize)
	if text := sheetText(e); !strings.Contains(text, b.Name) || !strings.Contains(text, "Process allocations (exact)") {
		t.Fatal(text)
	}
	e.leaveSheet()
	if e.sheet.text != "FixedUpdate" {
		t.Fatal("lost system filter")
	}
	e.leaveSheet()
	if e.sheet.name != "profiler" {
		t.Fatal(e.sheet.name)
	}
}

func TestProfilerRecordedVisitSelection(t *testing.T) {
	e := hierarchyStudio(t)
	parent := &sheet{name: "capture-parent"}
	first := &perf.SystemProfile{Diagnosis: perf.Diagnosis{Scene: "room", Frames: 1, First: 23, Last: 23}, Frames: []perf.FrameWork{{Frame: 23}}}
	second := &perf.SystemProfile{Diagnosis: perf.Diagnosis{Scene: "room", Frames: 1, First: 75, Last: 75}, Frames: []perf.FrameWork{{Frame: 75}}}
	e.recordedVisits(parent, []*perf.SystemProfile{first, second})
	clickField(t, e, "sheet/profiler-visits/1")
	clickField(t, e, "sheet/profiler-systems/frame/75")
	e.paint(testSize)
	if e.sheet.note != "#75   ·   room" || !strings.Contains(sheetText(e), "Process allocations (estimate)") {
		t.Fatal(sheetText(e))
	}
	e.leaveSheet()
	e.leaveSheet()
	if e.sheet.name != "profiler-visits" {
		t.Fatal(e.sheet.name)
	}
	e.leaveSheet()
	if e.sheet != parent {
		t.Fatal("lost recording sheet")
	}
}

func TestProfileByteCounters(t *testing.T) {
	e := hierarchyStudio(t)
	if e.profileMB(12582912) != "12.582912 MB" || e.deltaMB(-12582912) != "−12.582912 MB" || e.deltaMB(1001) != "+0.001001 MB" {
		t.Fatal("lost byte precision")
	}
	o := e.options()
	o.Language = langPortuguese
	e.prefs = &o
	if e.profileMB(1) != "0,000001 MB" || e.profileMB(1_000_000) != "1 MB" || e.deltaMB(0) != "0 MB" {
		t.Fatal("decimal MB in Portuguese")
	}
}
