package standalone

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/studio"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
)

func scenarioProject(t *testing.T, template string) (string, string) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "game")
	if err := project.CreateFrom(root, "Test", template); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "tests/play")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	return root, dir
}
func writeScenario(t *testing.T, file, body string) {
	t.Helper()
	if err := os.WriteFile(file, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}
func runScenarioCommand(t *testing.T, root string, args ...string) ([]byte, error) {
	t.Helper()
	var p playtestFlags
	cfg := studio.Config{Project: root}
	fs := flag.NewFlagSet("studio", flag.ContinueOnError)
	fs.StringVar(&cfg.Scenes, "scene", "", "scene path relative to project")
	p.register(fs)
	if err := fs.Parse(args); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err := p.run(t.Context(), &out, cfg, fs)
	return out.Bytes(), err
}
func TestAgentRegressionScenario(t *testing.T) {
	root, dir := scenarioProject(t, "first-person")
	walk := `{"steps":[{"action":"right","ticks":20,"expect":"moved"},{"action":"idle","ticks":10,"expect":"safe"},{"action":"left","ticks":20,"expect":"moved"},{"action":"idle","ticks":550,"expect":"grounded"}],"repeat":60}`
	path := filepath.Join(dir, "walk.json")
	writeScenario(t, path, walk)
	writeScenario(t, filepath.Join(dir, "other.json"), `{"scene":"other.scene","steps":[{"action":"idle","ticks":3}]}`)
	writeScenario(t, filepath.Join(dir, "recorded.json"), `{"scene":"scenes/main.scene","mode":"3d","moves":[{"method":"play.do","held":"idle","to":5,"ended":"done"}]}`)
	data, err := runScenarioCommand(t, root, "-regressions")
	var rows []studio.CheckResult
	if err != nil || json.Unmarshal(data, &rows) != nil || len(rows) != 2 || !rows[0].Passed || !rows[1].Passed || rows[1].Tick != 36000 {
		t.Fatal(err, string(data))
	}
	s := studio.NewPlaySession(root, project.FirstScene, "3d")
	got, err := callPlayTool(t.Context(), s, "trogon_regressions", nil)
	if err != nil || !reflect.DeepEqual(got, rows) {
		t.Fatal(err, got)
	}
	for _, bad := range []string{
		`{"steps":[{"action":"idle","ticks":2}],"moves":[]}`,
		`{"steps":[{"action":"idle","ticks":2}],"repeat":0}`,
		`{"steps":[{"action":"idle","ticks":2}],"repeat":1,"repeat":2}`,
		`{"steps":[{"action":"idle","ticks":2,"expected":"moved"}]}`,
		`{"steps":[{"action":"idle","ticks":2}],"trace":"AA=="}`,
	} {
		writeScenario(t, path, bad)
		if _, err := runScenarioCommand(t, root, "-regressions"); err == nil {
			t.Fatal(bad)
		}
	}
}
func TestAgentRegressionSaveFailure(t *testing.T) {
	root, _ := scenarioProject(t, "lift")
	script := filepath.Join(root, "scripts/lift.tmod")
	writeScenario(t, script, "var count=0\nfunc update(){count+=1\nif count==71 {y=1/0}}")
	file := filepath.Join(root, "test.json")
	writeScenario(t, file, `{"steps":[{"action":"idle","ticks":30,"expect":"running"}],"repeat":4}`)
	data, err := runScenarioCommand(t, root, "-playtest", "3d", "-playtest-scenario", file, "-playtest-save-failure")
	var r studio.AgentReport
	if err == nil || json.Unmarshal(data, &r) != nil || r.SavedTest == "" || r.Ticks != 71 {
		t.Fatal(string(data), err)
	}
	rows, err := studio.RunRegressions(t.Context(), root, project.FirstScene)
	if err != nil || len(rows) != 1 || rows[0].Passed || rows[0].Tick != 71 || rows[0].Step != 3 || rows[0].Source == nil || rows[0].Source.Line != 3 {
		t.Fatal(rows, err)
	}
	writeScenario(t, script, "func update(){y=1}")
	rows, err = studio.RunRegressions(t.Context(), root, project.FirstScene)
	if err != nil || len(rows) != 1 || !rows[0].Passed || rows[0].Tick != 120 {
		t.Fatal(rows, err)
	}
}

// All CI runners must reproduce the same reference, including the first
// jump. A round trip recorded on each host could hide platform differences.
func TestAgentRegressionPortableTrace(t *testing.T) {
	root := filepath.Join("..", "..", "examples", "minimal")
	data, err := runScenarioCommand(t, root, "-scene", "scenes/platform.scene", "-playtest", "3d",
		"-playtest-scenario", filepath.Join("testdata", "platform.json"))
	var r studio.AgentReport
	if err != nil || json.Unmarshal(data, &r) != nil || r.Test == nil || len(r.Test.Trace) != 800 ||
		r.Ticks != 100 || r.Failures != 0 || len(r.Observations) != 4 {
		t.Fatal(err, string(data))
	}
}

func TestAgentRegressionTrace(t *testing.T) {
	root, _ := scenarioProject(t, "first-person")
	path := filepath.Join(root, "walk.json")
	writeScenario(t, path, `{"steps":[{"action":"idle","ticks":20},{"action":"right","ticks":20}]}`)
	data, err := runScenarioCommand(t, root, "-playtest", "3d", "-playtest-scenario", path, "-playtest-record")
	var r studio.AgentReport
	if err != nil || json.Unmarshal(data, &r) != nil || r.SavedTest == "" || len(r.Test.Trace) != 320 {
		t.Fatal(string(data), err)
	}
	rows, err := studio.RunRegressions(t.Context(), root, project.FirstScene)
	if err != nil || len(rows) != 1 || !rows[0].Passed {
		t.Fatal(err, rows)
	}
	r.Test.Steps[1].Action = "left"
	changed, err := json.Marshal(r.Test)
	if err != nil {
		t.Fatal(err)
	}
	writeScenario(t, filepath.Join(root, r.SavedTest), string(changed))
	rows, err = studio.RunRegressions(t.Context(), root, project.FirstScene)
	if err != nil || len(rows) != 1 || rows[0].Passed || rows[0].Tick != 21 || rows[0].Step != 2 || rows[0].Unstable || !strings.Contains(rows[0].Reason, "diverged") {
		t.Fatal(rows, err)
	}
}
func TestAgentRegressionCustomAndBatch(t *testing.T) {
	root, dir := scenarioProject(t, "platformer")
	const plan = `{"steps":[{"action":"right","ticks":10,"expect":"arrived"}],"checks":{"arrived":{"at":"/tick","op":"eq","value":10}}}`
	s := studio.NewPlaySession(root, project.FirstScene, "2d")
	r, err := s.Step(t.Context(), studio.AgentStep{Action: "idle", Ticks: 2})
	if err != nil {
		t.Fatal(err)
	}
	args := `{"agents":[{"name":"one","scenario":` + plan + `},{"name":"two","scenario":{"steps":[{"action":"idle","ticks":2,"expect":"moved"}]}}]}`
	results, err := callPlayTool(t.Context(), s, "trogon_batch", json.RawMessage(args))
	if err != nil {
		t.Fatal(err)
	}
	batch := results.([]studio.TrialResult)
	if len(batch) != 2 || batch[0].Report.Ticks != 10 || batch[0].Report.Failures != 0 || batch[1].Report.Failures != 1 || batch[1].Report.Ticks != 2 {
		t.Fatal(batch)
	}
	if last, err := s.Report(); err != nil || last != r {
		t.Fatal(err, last)
	}
	writeScenario(t, filepath.Join(dir, "p.json"), plan)
	if data, err := runScenarioCommand(t, root, "-regressions", "-playtest", "2d"); err != nil {
		t.Fatal(err, string(data))
	}
	for _, arg := range []string{strings.Replace(args, "two", "one", 1), strings.Replace(args, "eq", "oops", 1)} {
		got, err := callPlayTool(t.Context(), s, "trogon_batch", json.RawMessage(arg))
		if err == nil && got.([]studio.TrialResult)[0].Report.Error == "" {
			t.Fatal(arg)
		}
	}
}
func TestAgentRegressionHourAndBudgets(t *testing.T) {
	root, dir := scenarioProject(t, "lift")
	p := filepath.Join(dir, "soak.json")
	writeScenario(t, p, `{"steps":[{"action":"idle","ticks":3600,"expect":"running"}],"repeat":60}`)
	rows, err := studio.RunRegressions(t.Context(), root, project.FirstScene)
	if err != nil || len(rows) != 1 || !rows[0].Passed || rows[0].Tick != 216000 {
		t.Fatal(err, rows)
	}
	if _, err := runScenarioCommand(t, root, "-playtest", "3d", "-playtest-scenario", p, "-playtest-record"); err == nil || !strings.Contains(err.Error(), "1 MiB") {
		t.Fatal("expected an oversized trace error", err)
	}
	for _, budget := range []string{`{"heap_bytes":1}`, `{"frame_ms":0.0000001}`} {
		writeScenario(t, p, `{"steps":[{"action":"idle","ticks":12}],"budget":`+budget+`}`)
		data, err := runScenarioCommand(t, root, "-regressions")
		if err == nil || !bytes.Contains(data, []byte("exceeded")) {
			t.Fatal(string(data), err)
		}
	}
}

// The hosted CI matrix uses the same budget path as a project suite.
// These are ceilings for the tiny reference scene, not renderer timings.
func TestAgentRegressionBudgetGate(t *testing.T) {
	root, dir := scenarioProject(t, "first-person")
	writeScenario(t, filepath.Join(dir, "budget.json"), `{"steps":[{"action":"right","ticks":18,"expect":"moved"},{"action":"left","ticks":18,"expect":"moved"}],"repeat":60,"budget":{"frame_ms":100,"heap_bytes":268435456}}`)
	rows, err := studio.RunRegressions(t.Context(), root, project.FirstScene)
	if err != nil || len(rows) != 1 || rows[0].Cost == nil || !rows[0].Passed || rows[0].Tick != 2160 {
		t.Fatal(rows, err)
	}
	cost := rows[0].Cost
	if cost.FrameMS <= 0 || cost.HeapBytes == 0 {
		t.Fatalf("no cost samples: %+v", cost)
	}
	t.Logf("peak tick %.3f ms, sampled heap %d bytes", cost.FrameMS, cost.HeapBytes)
}
