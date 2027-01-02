package code_test

import (
	"fmt"
	"math"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
	"github.com/trogonengine/trogon/foundation/core/gameplay/code"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func TestNestedBranchesAndGuards(t *testing.T) {
	s := code.New("Mechanism")
	gate := s.Entity("Gate")
	branch := code.If(code.Interact(),
		code.Toggle(),
		code.If(code.Flag(), code.Move(code.X, 1)).Else(code.Move(code.X, -1)),
	).Else(code.Move(code.Z, 3))
	steps := []code.Step{branch, code.Move(code.Y, 1), code.Require(code.Flag()), code.Send(32)}
	nodes, err := code.Compile(steps...)
	if err != nil {
		t.Fatal(err)
	}
	data, err := gameplay.Encode(nodes)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := gameplay.Decode(data)
	if err != nil || !slices.Equal(nodes, decoded) {
		t.Fatalf("lost branch edges %v\n%v\n%v", err, nodes, decoded)
	}
	gate.Do(steps...)
	check := s.Test("Rejoin")
	check.At(1).Interact(gate).Position(gate, code.X, 1).Position(gate, code.Z, 0).Sent(gate, 32)
	check.At(2).Position(gate, code.Z, 3).Sent(gate, 32)
	check.At(3).Interact(gate).Position(gate, code.X, 0).Position(gate, code.Y, 3).Sent(gate)
	fresh := s.Test("Reset")
	fresh.At(1).Flag(gate, false).Sent(gate).Position(gate, code.Y, 1)
	reports, err := s.RunTests()
	if err != nil {
		t.Fatal(err)
	}
	if len(reports) != 2 || reports[0].Passed != 8 || reports[1].Passed != 3 {
		t.Fatal(reports)
	}
}

func TestSharedStepLocationAndMismatch(t *testing.T) {
	s := code.New("Two lifts")
	_, _, line, _ := runtime.Caller(0)
	move := code.Approach(code.Y, 4, .25)
	a := s.Entity("A").Do(code.If(code.Start(), move).Else(code.Toggle()))
	b := s.Entity("B").Do(move)
	s.Test("Incorrect height").At(1).Position(a, code.Y, .3).Position(b, code.Y, .25)
	s.Test("Next case").At(1).Position(b, code.Y, .25)
	_, sources, err := s.BuildMapped()
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("code_test.go:%d", line+1)
	if len(sources[a.ID()]) != 3 || sources[a.ID()][1] != want || sources[b.ID()][0] != want {
		t.Fatal(sources)
	}
	reports, err := s.RunTests()
	if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "A.y") || len(reports) != 2 || reports[0].Failed != 1 || reports[1].Passed != 1 {
		t.Fatal(reports, err)
	}
}

func TestCompilerBounds(t *testing.T) {
	chain := code.Toggle()
	for range gameplay.MaxNodes - 1 {
		chain = code.If(code.Interact(), chain)
	}
	if nodes, err := code.Compile(chain); err != nil || len(nodes) != gameplay.MaxNodes {
		t.Fatal(nodes, err)
	}
	for range 1000 {
		chain = code.If(code.Interact(), chain)
	}
	for _, step := range []code.Step{
		chain, {}, code.If(code.Flag()), code.Require(code.Flag()).Else(code.Toggle()),
		code.Move(code.X, 1).Else(code.Toggle()), code.Send(33), code.If(code.Every(0), code.Toggle()),
		code.Require(code.Signal(0)), code.Approach(code.Y, 1, 0), code.Move(99, 1),
	} {
		if _, err := code.Compile(step); err == nil {
			t.Error("accepted invalid program")
		}
	}
}

func TestBuildDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		want string
		add  func(*code.Scene)
	}{
		{"duplicate entity", func(s *code.Scene) { s.Entity("Box"); s.Entity("Box") }},
		{"duplicate test", func(s *code.Scene) {
			box := s.Entity("Box").Do(code.Toggle())
			s.Test("Move").At(1).Flag(box, true)
			s.Test("Move").At(2).Flag(box, false)
		}},
		{"invalid test name", func(s *code.Scene) { s.Test("Bad\nname").At(1).Sent(s.Entity("Box").Do(code.Toggle())) }},
		{"gfx.light", func(s *code.Scene) { s.Entity("Box").Do(code.Light(2)) }},
		{"intensity", func(s *code.Scene) { s.Entity("Lamp").PointLight(-1, 2) }},
		{"position", func(s *code.Scene) { s.Entity("Box").At(0, float32(math.NaN()), 0) }},
		{"tick", func(s *code.Scene) { s.Test("Timing").At(0).Flag(s.Entity("Box").Do(code.Toggle()), true) }},
		{"from this scene", func(s *code.Scene) { s.Entity("Box"); s.Test("Wrong").At(1).Sent(code.New("Other").Entity("Box")) }},
		{"invalid position axis", func(s *code.Scene) { s.Test("Axis").At(1).Position(s.Entity("Box"), 55, 1) }},
		{"repeated channel", func(s *code.Scene) { s.Test("Channels").At(1).Pending(s.Entity("Box").Do(code.Toggle()), 1, 1) }},
	} {
		t.Run(tc.want, func(t *testing.T) {
			s := code.New("Invalid")
			tc.add(s)
			st, sources, err := s.BuildMapped()
			if st != nil || sources != nil || err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatal(st, sources, err)
			}
		})
	}
}

func TestStableIDsAndDiagram(t *testing.T) {
	build := func(reverse bool) string {
		s := code.New("Lifts")
		names := []string{"Button", "Door\"] --> injected"}
		if reverse {
			slices.Reverse(names)
		}
		for _, name := range names {
			e := s.Entity(name)
			if name == "Button" {
				e.Do(code.If(code.Interact(), code.Send(2)))
			} else {
				e.Do(code.If(code.Signal(2), code.Toggle()))
			}
		}
		st, err := s.Build()
		if err != nil {
			t.Fatal(err)
		}
		diagram, err := gameplay.Mermaid(st)
		if err != nil {
			t.Fatal(err)
		}
		return diagram
	}
	first := build(false)
	if first != build(true) || strings.Contains(first, "--> injected") || !strings.Contains(first, "next tick") {
		t.Fatal(first)
	}
}

// Exercise the game scheduler independently of the test runner and Studio.
func TestCodeInPlayWorld(t *testing.T) {
	s := code.New("Door")
	button := s.Entity("Button").Do(code.If(code.Interact(), code.Send(3)))
	door := s.Entity("Door").Do(code.If(code.Signal(3), code.Set(code.Y, 2)))
	authored, err := s.Build()
	if err != nil {
		t.Fatal(err)
	}
	app := core.NewApp(store.NewPlugin(), gameplay.Plugin{})
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	w, err := app.CreateWorld(core.WorldConfig{Name: "game", Mode: core.WorldPlay})
	if err != nil {
		t.Fatal(err)
	}
	st, _ := world.StoreOf(w)
	if skipped, err := world.Instantiate(st, world.Capture(authored, core.ScenePersist), core.ScenePersist); err != nil || skipped != 0 {
		t.Fatal(skipped, err)
	}
	if err := gameplay.Trigger(st, button.ID()); err != nil {
		t.Fatal(err)
	}
	for _, want := range []float32{0, 2} {
		if err := (core.ManualDriver{}).Step(app); err != nil {
			t.Fatal(err)
		}
		obj, _ := st.Lookup(door.ID())
		if y := st.Get(obj, world.TransformComponentID).(*world.Transform).Position[1]; y != want {
			t.Fatalf("Y = %g, want %g", y, want)
		}
	}
}
