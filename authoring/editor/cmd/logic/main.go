// Command logic checks, diagrams and simulates gameplay rules in a standalone
// scene or a trusted Go package. Only propose -stage writes a review file beside the scene.
package main

import (
	"encoding/json/v2"
	"flag"
	"fmt"
	"io"
	"math/bits"
	"os"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/internal/rulechange"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
	"github.com/trogonengine/trogon/foundation/core/gameplay/scenario"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

type sceneTypes struct{ core.BasePlugin }

func (sceneTypes) ID() string                  { return "logic.types" }
func (sceneTypes) Requires() []core.Capability { return []core.Capability{world.Capability} }
func (sceneTypes) Build(a *core.App) error {
	return world.Register(a, world.Define[gfx.SceneLight](gfx.DefaultSceneLight()))
}

type graph struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Rules      []string `json:"rules"`
	Operations int      `json:"operations"`
	entity     world.Entity
	nodes      []gameplay.Node
}
type channelReport struct {
	Channel   int      `json:"channel"`
	Senders   []string `json:"senders"`
	Receivers []string `json:"receivers"`
}

type report struct {
	Channels []channelReport `json:"channels"`
	Graphs   []graph         `json:"graphs"`
	Warnings []string        `json:"warnings"`
}

func inspect(st world.Store) (report, error) {
	var r report
	var channels [gameplay.MaxChannels]channelReport
	for i := range st.Len() {
		obj := st.At(i)
		g, ok := st.Get(obj, gameplay.GraphComponentID).(*gameplay.Graph)
		if !ok {
			continue
		}
		id := st.ID(obj).String()
		name := id
		if component, ok := st.Get(obj, world.NameComponentID).(*world.Name); ok && component.Text.String() != "" {
			name = component.Text.String()
		}
		lines, err := gameplay.Rules(g.Nodes)
		if err != nil {
			return r, fmt.Errorf("%s: %w", name, err)
		}
		nodes, err := gameplay.Compile(lines)
		if err == nil {
			err = gameplay.ValidateComponents(st, obj, nodes)
		}
		if err != nil {
			return r, fmt.Errorf("%s (%s): %w", name, id, err)
		}
		ports := gameplay.SignalChannels(nodes)
		for i := range channels {
			c := &channels[i]
			bit := gameplay.Signal(i + 1)
			if ports.Sends&bit != 0 {
				c.Senders = append(c.Senders, id)
			}
			if ports.Listens&bit != 0 {
				c.Receivers = append(c.Receivers, id)
			}
		}
		r.Graphs = append(r.Graphs, graph{id, name, lines, len(nodes), obj, nodes})
	}
	if len(r.Graphs) == 0 {
		return r, fmt.Errorf("no gameplay.graph components in scene")
	}
	for i, c := range channels {
		if len(c.Senders)+len(c.Receivers) == 0 {
			continue
		}
		channel := i + 1
		c.Channel = channel
		r.Channels = append(r.Channels, c)
		if len(c.Receivers) == 0 {
			r.Warnings = append(r.Warnings, fmt.Sprintf("channel %d has no receiver", channel))
		}
		if len(c.Senders) == 0 {
			r.Warnings = append(r.Warnings, fmt.Sprintf("channel %d has no sender in this scene", channel))
		}
	}
	return r, nil
}

func run(args []string, in io.Reader, out io.Writer) error {
	usage := fmt.Errorf(`usage: logic check -code DIR
       logic test -code [-case NAME] DIR
       logic graph -code [-ticks N] [-case NAME | -interact ENTITY | -signal ENTITY:CHANNEL] DIR
       logic run -code [-ticks N] [-case NAME | -interact ENTITY | -signal ENTITY:CHANNEL] [-trace [-from N]] [-entity ENTITY] DIR
       logic check|graph [-proposal] SCENE|-
       logic run [-proposal] [-ticks N] [-trace] [-interact NAME_OR_UUID] SCENE|-
       logic test [-proposal] [-case PATH] SCENE
       logic propose -entity NAME_OR_UUID [-line N] [-stage] SCENE < rules.txt
       logic propose -batch [-stage] SCENE < edits.json`)
	if len(args) == 0 {
		return usage
	}
	opts := flag.NewFlagSet("logic", flag.ContinueOnError)
	opts.SetOutput(io.Discard)
	var replay replayOptions
	var proposal, fromCode bool
	var draft proposalOptions
	if args[0] != "propose" {
		opts.BoolVar(&proposal, "proposal", false, "preview the staged rules instead of the saved rules")
		opts.BoolVar(&fromCode, "code", false, "build a trusted Go scene package")
	}
	switch args[0] {
	case "propose":
		opts.StringVar(&draft.entity, "entity", "", "graph name or UUID")
		opts.IntVar(&draft.line, "line", 0, "one-based line to replace, default whole program")
		opts.BoolVar(&draft.batch, "batch", false, "read an array of graph edits as JSON")
		opts.BoolVar(&draft.stage, "stage", false, "write a review file beside the scene")
	case "run", "graph":
		opts.IntVar(&replay.ticks, "ticks", 1, "fixed ticks")
		opts.StringVar(&replay.interact, "interact", "", "interact once before tick 1")
		opts.StringVar(&replay.signal, "signal", "", "deliver ENTITY:CHANNEL before tick 1 in Go")
		opts.StringVar(&replay.name, "case", "", "replay inputs from a named Go test")
		if args[0] == "run" {
			opts.BoolVar(&replay.trace, "trace", false, "show execution paths")
			opts.IntVar(&replay.from, "from", 1, "first Go tick to print with -trace")
			opts.StringVar(&replay.entity, "entity", "", "Go graph name or UUID to print")
		}
	case "test":
		opts.StringVar(&replay.name, "case", "", "Go test name or scenario path")
	case "check":
	default:
		return usage
	}
	if err := opts.Parse(args[1:]); err != nil || opts.NArg() != 1 {
		return usage
	}
	if args[0] == "run" || args[0] == "graph" {
		if err := replay.validate(opts, args[0], fromCode, usage); err != nil {
			return err
		}
	}
	path := opts.Arg(0)
	if fromCode {
		if path == "-" || proposal || path == "" {
			return usage
		}
		return runCode(args[0], path, replay, out)
	}
	source := in
	if path == "-" && (proposal || args[0] == "propose" || args[0] == "test" && replay.name == "") {
		return usage
	}
	if path != "-" {
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		in = f
	}
	data, err := io.ReadAll(in)
	if err != nil {
		return err
	}
	a := core.NewApp(store.NewPlugin(), sceneTypes{}, gameplay.Plugin{})
	if err = a.Start(); err != nil {
		return err
	}
	defer a.Shutdown()
	w, err := a.CreateWorld(core.WorldConfig{Name: "rules", Mode: core.WorldPlay})
	if err != nil {
		return err
	}
	st, _ := world.StoreOf(w)
	sc, err := world.ParseScene(data, st.Types(), world.SceneMigrations())
	if err != nil {
		return err
	}
	if _, err = world.Instantiate(st, sc, core.ScenePersist); err != nil {
		return err
	}
	if proposal {
		change, err := rulechange.Load(path)
		if err != nil {
			return err
		}
		if err := change.Preview(st); err != nil {
			return err
		}
	}
	if args[0] == "test" {
		return runTest(st, path, replay.name, out)
	}
	if args[0] == "graph" {
		diagram, err := gameplay.Mermaid(st)
		if err != nil {
			return err
		}
		_, err = io.WriteString(out, diagram)
		return err
	}
	r, err := inspect(st)
	if err != nil {
		return err
	}
	switch args[0] {
	case "propose":
		return draft.propose(path, source, out, st, r.Graphs)
	case "run":
		return simulate(out, st, r.Graphs, replay.ticks, replay.interact, replay.trace)
	}
	return writeJSON(out, r)
}

func runTest(st world.Store, path, casePath string, out io.Writer) error {
	if casePath == "" {
		casePath = path + scenario.Suffix
	}
	f, err := os.Open(casePath)
	if err != nil {
		return err
	}
	defer f.Close()
	spec, err := scenario.Read(f)
	if err != nil {
		return err
	}
	test, err := spec.Start(st)
	if err != nil {
		return err
	}
	for !test.Done() {
		if err := test.Step(st); err != nil {
			return err
		}
	}
	if err := writeJSON(out, test.Report); err != nil {
		return err
	}

	for _, c := range test.Report.Checks {
		if !c.OK {
			return fmt.Errorf("%d checks failed. First mismatch at tick %d on %s.%s: expected %v, got %v", test.Report.Failed, c.Tick, c.Entity, c.Field, c.Expected, c.Actual)
		}
	}
	return nil
}

func writeJSON(w io.Writer, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = w.Write(append(data, '\n'))
	return err
}

// Operation and channel masks are one-based in CLI output.
func numbers(mask uint32) []int {
	var ids []int
	for mask != 0 {
		ids = append(ids, bits.TrailingZeros32(mask)+1)
		mask &= mask - 1
	}
	return ids
}

type traceReport struct {
	Visited  []int `json:"visited"`
	Passed   []int `json:"passed"`
	Sent     []int `json:"sent"`
	Received []int `json:"received"`
}

func simulate(out io.Writer, st world.Store, graphs []graph, ticks int, interact string, trace bool) error {
	if interact != "" {
		target, err := findGraph(graphs, interact)
		if err != nil {
			return err
		}
		if err := gameplay.Trigger(st, st.ID(target.entity)); err != nil {
			return err
		}
	}
	var runner gameplay.Runner
	for i := 1; i <= ticks; i++ {
		if i == ticks && trace {
			runner.Traces = make(map[uuid.UUID]gameplay.Trace, len(graphs))
		}
		if err := runner.Step(st, uint64(i)); err != nil {
			return fmt.Errorf("tick %d: %w", i, err)
		}
		st.Propagate()
	}
	type state struct {
		ID        string       `json:"id"`
		Name      string       `json:"name"`
		Position  []float32    `json:"position,omitempty"`
		Intensity *float32     `json:"intensity,omitempty"`
		Flag      bool         `json:"flag"`
		Pending   []int        `json:"pending"`
		Trace     *traceReport `json:"trace,omitzero"`
	}
	var states []state
	for _, item := range graphs {
		e := item.entity
		g := st.Get(e, gameplay.GraphComponentID).(*gameplay.Graph)
		s := state{ID: item.ID, Name: item.Name, Flag: g.Flag}
		if tr, ok := st.Get(e, world.TransformComponentID).(*world.Transform); ok {
			s.Position = tr.Position[:]
		}
		if light, ok := st.Get(e, gfx.SceneLightComponentID).(*gfx.SceneLight); ok {
			s.Intensity = &light.Intensity
		}
		s.Pending = numbers(g.Pending)
		if trace {
			t := runner.Traces[st.ID(e)]
			s.Trace = &traceReport{numbers(t.Visited), numbers(t.Passed), numbers(t.Sent), numbers(t.Received)}
		}
		states = append(states, s)
	}
	return writeJSON(out, struct {
		Tick     int     `json:"tick"`
		Entities []state `json:"entities"`
	}{ticks, states})
}
