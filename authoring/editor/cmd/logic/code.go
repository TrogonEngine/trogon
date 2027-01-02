package main

import (
	"context"
	"fmt"
	"io"
	"slices"

	"github.com/trogonengine/trogon/authoring/editor/internal/goscene"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
	"github.com/trogonengine/trogon/foundation/core/gameplay/scenario"
)

func quantity(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// Execution is opt-in. Plain scene commands never compile a directory
// or execute a program selected by a scene file.
func runCode(command, dir string, replay replayOptions, out io.Writer) error {
	p, err := goscene.Build(context.Background(), dir)
	if err != nil {
		return err
	}
	switch command {
	case "graph":
		if replay.durationSet || replay.name != "" || replay.interact != "" || replay.signal != "" {
			break
		}
		diagram, err := gameplay.Mermaid(p.Store)
		if err != nil {
			return err
		}
		_, err = io.WriteString(out, diagram)
		return err
	case "check":
		_, err = fmt.Fprintf(out, "%s  ·  %s  ·  %s  ·  %s\n", p.Name, quantity(p.Store.Len(), "entity", "entities"), quantity(len(p.Locations), "graph", "graphs"), quantity(len(p.Tests), "test", "tests"))
		return err
	}
	if name := replay.name; name != "" {
		at := slices.IndexFunc(p.Tests, func(t scenario.Scenario) bool { return t.Name == name })
		if at < 0 {
			return fmt.Errorf("no test named %q", name)
		}
		p.Tests = p.Tests[at : at+1]
	}
	if command != "test" {
		return replay.execute(p, command == "graph", out)
	}
	reports, err := p.RunTests()
	for _, r := range reports {
		if _, writeErr := fmt.Fprintf(out, "%s  ·  %d passed, %d failed in %s\n", r.Name, r.Passed, r.Failed, quantity(r.Ticks, "tick", "ticks")); writeErr != nil {
			return writeErr
		}
	}
	return err
}
