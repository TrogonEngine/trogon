package standalone

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/studio"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
)

func TestAgentRegressionEntryPoints(t *testing.T) {
	root := filepath.Join(t.TempDir(), "game")
	if err := project.CreateFrom(root, "Test", "lift"); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "tests/play")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	fs := flag.NewFlagSet("studio", flag.ContinueOnError)
	var opt playtestFlags
	opt.register(fs)
	if err := fs.Parse([]string{"-regressions"}); err != nil || !opt.specified(fs) {
		t.Fatal(err)
	}
	cfg := studio.Config{Project: root}
	var out bytes.Buffer
	if err := opt.run(t.Context(), &out, cfg, fs); err == nil || out.String() != "[]\n" {
		t.Fatal("empty suite", err, out.String())
	}
	const replay = `{"scene":"scenes/main.scene","mode":"3d","moves":[{"method":"play.do","held":"idle","to":5,"ended":"done"}]}`
	if err := os.WriteFile(filepath.Join(dir, "lift.json"), []byte(replay), 0600); err != nil {
		t.Fatal(err)
	}
	session := studio.NewPlaySession(root, project.FirstScene, "3d")
	run := func(pass bool) {
		t.Helper()
		out.Reset()
		err := opt.run(t.Context(), &out, cfg, fs)
		var checks []studio.CheckResult
		if (err == nil) != pass || json.Unmarshal(out.Bytes(), &checks) != nil || len(checks) != 1 || checks[0].Passed != pass {
			t.Fatal(err, out.String())
		}
		data, err := callPlayTool(t.Context(), session, "trogon_regressions", nil)
		if err != nil || !reflect.DeepEqual(data, checks) {
			t.Fatal(err, data, checks)
		}
	}
	run(true)
	if err := os.WriteFile(filepath.Join(root, "scripts/lift.tmod"), []byte("func update(){y=1/0}"), 0600); err != nil {
		t.Fatal(err)
	}
	run(false)
}
