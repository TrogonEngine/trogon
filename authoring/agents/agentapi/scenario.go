//go:build agentapi

package agentapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"

	request "github.com/trogonengine/trogon/authoring/agents/internal/params"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/testing/playtest"
)

// Scenarios lets test.run and test.save run the project's playtest
// scenarios (blueprint §10, M5.4).
type Scenarios struct {
	// Dir is the scenario corpus: test.run reads <name>.json from it and
	// test.save writes there.
	Dir string
	// Run runs one scenario's bytes as the project's Go runner does (see
	// [playtest.Suite.RunData]), with the mutation check when fault is
	// set. Its error is for an invalid request or cancellation only.
	Run func(ctx context.Context, name string, data []byte, fault bool) (playtest.Case, *playtest.Fault, error)

	// Snapshot and RunFiles let test.run and test.save run a scenario in
	// an agent's workspace (blueprint §16.8: a scenario "names its world
	// (a workspace, never an edit world)"), so the agent checks what it
	// built before it merges. Snapshot is called on the App goroutine
	// with the workspace's authored world and returns the project files
	// that world stands for, such as {"depot.scene": ...}. RunFiles runs
	// as Run does, with those files in place of the project's. A host
	// that sets neither runs scenarios against its project files only.
	Snapshot func(w *core.World) (map[string][]byte, error)
	RunFiles func(ctx context.Context, name string, data []byte, fault bool, files map[string][]byte) (playtest.Case, *playtest.Fault, error)
}

// runner returns how to run scenarios for a call: against the project's
// files, or, when world names a workspace, against the files the
// workspace's authored world stands for. The workspace must belong to the
// calling session.
func (p *Plugin) runner(ctx context.Context, c *conn, s *Scenarios, name string) (func(ctx context.Context, name string, data []byte, fault bool) (playtest.Case, *playtest.Fault, error), error) {
	if name == "" {
		return s.Run, nil
	}
	if kind, _, ok := agent.ParseWorld(name); !ok || kind != agent.WorldWorkspace {
		return nil, errorf(core.CodeInvalid, "scenarios run in a workspace, ws:<id>, or against the project's files; %q is neither", name)
	}
	if s.Snapshot == nil || s.RunFiles == nil {
		return nil, errorf(core.CodeNotFound, "this host runs scenarios against its project files only; omit world")
	}
	var files map[string][]byte
	err := p.do(ctx, func() error {
		w, ws, err := p.world(name)
		if err != nil {
			return err
		}
		if ws.owner != c.sess.id {
			return errorf(core.CodeDenied, "workspace %s belongs to another session", name)
		}
		if files, err = s.Snapshot(w); err != nil {
			return errorf(core.CodeInvalid, "cannot write %s out for the scenario: %v", name, err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, n string, data []byte, fault bool) (playtest.Case, *playtest.Fault, error) {
		return s.RunFiles(ctx, n, data, fault, files)
	}, nil
}

// maxScenarioNames caps the scenarios of one test.run.
const maxScenarioNames = 64

// scenarioResult is one scenario's outcome.
type scenarioResult struct {
	Case  playtest.Case   `json:"case"`
	Fault *playtest.Fault `json:"fault,omitempty"`
	// Passed: the scenario passed and, when checked, its mutation was
	// detected.
	Passed bool `json:"passed"`
}

func result(c playtest.Case, f *playtest.Fault) scenarioResult {
	return scenarioResult{Case: c, Fault: f, Passed: c.Failure == "" && (f == nil || f.Status == playtest.Detected)}
}

func (p *Plugin) scenarios() (*Scenarios, error) {
	s := p.cfg.Scenarios
	if s == nil || s.Run == nil || s.Dir == "" {
		return nil, errorf(core.CodeNotFound, "this host runs no scenarios")
	}
	return s, nil
}

// testRun runs saved scenarios by name, or one inline scenario.
func (p *Plugin) testRun(ctx context.Context, cn *conn, params json.RawMessage) (any, error) {
	in, err := decode[request.TestRun](params)
	if err != nil {
		return nil, err
	}
	s, err := p.scenarios()
	if err != nil {
		return nil, err
	}
	inline := len(in.Scenario) > 0
	switch {
	case inline == (len(in.Names) > 0):
		return nil, errorf(core.CodeInvalid, "give names of saved scenarios or one inline scenario")
	case len(in.Names) > maxScenarioNames:
		return nil, errorf(core.CodeQuota, "at most %d scenarios per call", maxScenarioNames)
	case inline && in.Name == "":
		in.Name = "inline"
	}
	runScenario, err := p.runner(ctx, cn, s, in.World)
	if err != nil {
		return nil, err
	}
	var out struct {
		World   string           `json:"world,omitempty"`
		Results []scenarioResult `json:"results"`
	}
	out.World = in.World
	run := func(name string, data []byte) error {
		c, f, err := runScenario(ctx, name, data, in.CheckFault)
		if err != nil {
			return scenarioError(ctx, err)
		}
		out.Results = append(out.Results, result(c, f))
		return nil
	}
	if inline {
		return out, run(in.Name, in.Scenario)
	}
	for _, name := range in.Names {
		data, err := readScenario(s.Dir, name)
		if errors.Is(err, errBadName) {
			return nil, errorf(core.CodeInvalid, "invalid scenario name %q", name)
		}
		if err != nil {
			// The runner reports an unreadable file as that case's failure.
			out.Results = append(out.Results, result(playtest.Case{Name: name, Failure: "scenario file unavailable"}, nil))
			continue
		}
		if err := run(name, data); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// testSave checks a new scenario and saves it: it must pass, and fail
// under its own mutation (blueprint §15.10).
func (p *Plugin) testSave(ctx context.Context, cn *conn, params json.RawMessage) (any, error) {
	in, err := decode[request.TestSave](params)
	if err != nil {
		return nil, err
	}
	s, err := p.scenarios()
	if err != nil {
		return nil, err
	}
	if !validScenarioName(in.Name) {
		return nil, errorf(core.CodeInvalid, "invalid scenario name %q", in.Name)
	}
	if len(in.Scenario) == 0 {
		return nil, errorf(core.CodeInvalid, "missing scenario")
	}
	root, err := os.OpenRoot(s.Dir)
	if err != nil {
		return nil, errorf(core.CodeInternal, "cannot open the scenario directory")
	}
	defer root.Close()
	path := in.Name + ".json"
	if _, err := root.Lstat(path); err == nil && !in.Replace {
		return nil, errorf(core.CodeConflict, "scenario %q exists; pass replace to overwrite it", in.Name)
	}
	runScenario, err := p.runner(ctx, cn, s, in.World)
	if err != nil {
		return nil, err
	}
	c, f, err := runScenario(ctx, in.Name, in.Scenario, true)
	if err != nil {
		return nil, scenarioError(ctx, err)
	}
	switch {
	case c.Failure != "":
		return nil, errorf(core.CodeInvalid, "the scenario fails at step %d: %s", c.Step, clip(c.Failure))
	case f == nil || f.Status != playtest.Detected:
		why := "no mutation check ran"
		if f != nil {
			why = f.Status + ": " + clip(f.Detail)
		}
		return nil, errorf(core.CodeInvalid, "a new scenario must fail under its mutation (%s); add a mutation it detects", why)
	}
	if err := writeScenario(root, path, in.Scenario); err != nil {
		return nil, errorf(core.CodeInternal, "cannot save the scenario: %v", err)
	}
	return struct {
		Saved  string         `json:"saved"`
		Result scenarioResult `json:"result"`
	}{path, result(c, f)}, nil
}

func scenarioError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return errorf(core.CodeInvalid, "%v", err)
}

// clip shortens a runner's message for an error.
func clip(s string) string {
	if len(s) > 200 {
		cut := 200
		for cut > 0 && s[cut]&0xC0 == 0x80 {
			cut--
		}
		s = s[:cut] + "…"
	}
	return s
}

var errBadName = errors.New("invalid scenario name")

// validScenarioName follows the playtest runner's file stems.
func validScenarioName(s string) bool {
	return s != "" && s != "." && s != ".." && !strings.ContainsAny(s, "/\\\x00") && len(s) <= 128
}

// readScenario reads a regular file of the corpus, as the runner does.
func readScenario(dir, name string) ([]byte, error) {
	if !validScenarioName(name) {
		return nil, errBadName
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	path := name + ".json"
	info, err := root.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fs.ErrInvalid
	}
	f, err := root.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	// One byte past the runner's limit, so it still reports the oversize.
	return io.ReadAll(io.LimitReader(f, 1<<20+1))
}

// writeScenario writes data unchanged, so the saved file has the scenario
// hash test.run reported, through a temporary file and a rename, so a
// reader never sees half a scenario.
func writeScenario(root *os.Root, path string, data []byte) error {
	tmp := fmt.Sprintf(".%s.tmp", path)
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = root.Rename(tmp, path)
	}
	if err != nil {
		_ = root.Remove(tmp)
	}
	return err
}
