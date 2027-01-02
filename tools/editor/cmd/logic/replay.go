package main

import (
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
	"github.com/trogonengine/trogon/foundation/core/gameplay/code"
	"github.com/trogonengine/trogon/foundation/core/gameplay/scenario"
)

type replayOptions struct {
	name, interact, signal, entity string
	ticks, from                    int
	durationSet, trace             bool
}

func (o *replayOptions) validate(opts *flag.FlagSet, command string, fromCode bool, usage error) error {
	seen := map[string]bool{}
	opts.Visit(func(f *flag.Flag) { seen[f.Name] = true })
	o.durationSet = seen["ticks"]
	if !fromCode {
		if seen["signal"] || seen["case"] || seen["from"] || seen["entity"] {
			return usage
		}
		if command == "graph" && (seen["ticks"] || seen["interact"]) {
			return usage
		}
	}
	if o.ticks < 1 || o.ticks > scenario.MaxTicks {
		return fmt.Errorf("ticks must be in 1..%d", scenario.MaxTicks)
	}
	sources := 0
	for _, key := range []string{"case", "interact", "signal", "entity"} {
		if !seen[key] {
			continue
		}
		if opts.Lookup(key).Value.String() == "" {
			return fmt.Errorf("-%s requires a value", key)
		}
		if key != "entity" {
			sources++
		}
	}
	if sources > 1 {
		return fmt.Errorf("choose one input source: -case, -interact or -signal")
	}
	if seen["from"] && !o.trace {
		return fmt.Errorf("-from requires -trace")
	}
	return nil
}

// A Go test supplies its entire input schedule. Replay deliberately skips
// assertions so an agent can inspect a failing case on either side of a check.
func (o replayOptions) execute(p *code.Program, diagram bool, out io.Writer) error {
	var inputs []scenario.Input
	switch {
	case o.name != "":
		spec := p.Tests[0]
		inputs = spec.Inputs
		if !o.durationSet {
			for _, c := range spec.Checks {
				o.ticks = max(o.ticks, c.Tick)
			}
		}
	case o.interact != "":
		inputs = []scenario.Input{{Tick: 1, Entity: o.interact, Action: "interact"}}
	case o.signal != "":
		i := strings.LastIndexByte(o.signal, ':')
		ch, err := strconv.Atoi(o.signal[i+1:])
		if i < 1 || err != nil || gameplay.Signal(ch) == 0 {
			return fmt.Errorf("use -signal ENTITY:CHANNEL with a channel in 1..%d", gameplay.MaxChannels)
		}
		inputs = []scenario.Input{{Tick: 1, Entity: o.signal[:i], Action: "signal", Channel: ch}}
	}
	if o.trace && (o.from < 1 || o.from > o.ticks) {
		return fmt.Errorf("-from must be in 1..%d", o.ticks)
	}
	run, err := scenario.StartReplay(p.Store, inputs, o.ticks)
	if err != nil {
		return err
	}
	var graphs []graph
	if !diagram {
		r, err := inspect(p.Store)
		if err != nil {
			return err
		}
		graphs = r.Graphs
		if o.entity != "" {
			g, err := findGraph(graphs, o.entity)
			if err != nil {
				return err
			}
			graphs = []graph{*g}
		}
	}
	for tick := 1; tick <= o.ticks; tick++ {
		if tick < o.ticks && (!o.trace || tick < o.from) {
			if err := run.Step(p.Store); err != nil {
				return err
			}
			continue
		}
		paths, err := run.StepTraced(p.Store)
		if err != nil {
			return err
		}
		if diagram {
			graph, err := gameplay.MermaidTrace(p.Store, paths)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(out, "%s%%%% Tick %d\n", graph, tick)
			return err
		}
		if _, err = io.WriteString(out, describeTick(p, tick, graphs, paths, o.trace)); err != nil {
			return err
		}
	}
	return nil
}

func describeTick(p *code.Program, tick int, graphs []graph, paths map[uuid.UUID]gameplay.Trace, trace bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Tick %d\n", tick)
	for _, item := range graphs {
		obj := item.entity
		id := p.Store.ID(obj)
		t := paths[id]
		g := p.Store.Get(obj, gameplay.GraphComponentID).(*gameplay.Graph)
		fmt.Fprintf(&b, "  %s  flag=%t", item.Name, g.Flag)
		if tr, ok := p.Store.Get(obj, world.TransformComponentID).(*world.Transform); ok {
			fmt.Fprintf(&b, "  position=%v", tr.Position)
		}
		if light, ok := p.Store.Get(obj, gfx.SceneLightComponentID).(*gfx.SceneLight); ok {
			fmt.Fprintf(&b, "  intensity=%g", light.Intensity)
		}
		fmt.Fprintf(&b, "  sent=%v  pending=%v  received=%v\n", numbers(t.Sent), numbers(g.Pending), numbers(t.Received))
		if !trace {
			continue
		}
		for i, n := range item.nodes {
			if t.Visited&(1<<i) == 0 {
				continue
			}
			fmt.Fprintf(&b, "    %d  %s", i+1, code.Call(n))
			if n.Branch() {
				fmt.Fprintf(&b, " = %t", t.Passed&(1<<i) != 0)
			}
			if lines := p.Locations[id]; i < len(lines) && lines[i] != "" {
				fmt.Fprintf(&b, "  %s", lines[i])
			}
			b.WriteByte('\n')
		}
	}
	return b.String()
}
