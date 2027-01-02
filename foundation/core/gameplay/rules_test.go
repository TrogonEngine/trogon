package gameplay_test

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/gameplay"
)

func TestCompiledRules(t *testing.T) {
	source := []string{
		"when signal 1 then toggle",
		"when flag then approach y 1.6 by 0.025 else approach y 0.1 by 0.025",
	}
	ops, mapping, err := gameplay.CompileMapped(source)
	must(t, err)
	want := []gameplay.Node{
		{Op: gameplay.Receive, Channel: 1, Next: 2, Else: 3},
		{Op: gameplay.Toggle, Next: 3},
		{Op: gameplay.Flag, Next: 4, Else: 5},
		{Op: gameplay.Approach, Axis: 1, Value: 1.6, Speed: .025},
		{Op: gameplay.Approach, Axis: 1, Value: .1, Speed: .025},
	}
	if !slices.Equal(ops, want) || !slices.Equal(mapping, []int{0, 0, 1, 1, 1}) {
		t.Fatalf("instructions %v map %v", ops, mapping)
	}
	data, err := gameplay.Encode(ops)
	must(t, err)
	lines, err := gameplay.Rules(data)
	must(t, err)
	if !slices.Equal(source, lines) {
		t.Fatal(lines)
	}
}

func TestRuleDiagnostics(t *testing.T) {
	for _, bad := range []string{"", "when", "when start then", "when start then toggle else", "when interact then signal 1", "when every 1.2 then move x 1", "move", "move t 1", "move x nan", "approach z 1 by 0", "send 33", "send 0", "require flag else nowhere", "require start else first", "first: toggle", "move x 1 -> first", "when light 1 then toggle", "when start then move x 1 trailing", "when flag then light 1 else toggle else toggle", "set y 5 ->", "require", "toggle extra", "bad", strings.Repeat("a", 257)} {
		if _, err := gameplay.Compile([]string{"first: toggle", bad}); err == nil || !strings.Contains(err.Error(), "rule 2") {
			t.Errorf("bad rule %q: %v", bad, err)
		}
	}
	lines := slices.Repeat([]string{"when flag then toggle"}, 16)
	if _, err := gameplay.Compile(lines); err != nil {
		t.Fatal(err)
	}
	if _, err := gameplay.Compile(append(lines, "toggle")); err == nil {
		t.Fatal("expanded past the instruction budget")
	}
}

func TestRuleForwardLabel(t *testing.T) {
	nodes, err := gameplay.Compile([]string{"require interact else idle", "send 32 -> end", "idle: when every 60 then turn y 1"})
	must(t, err)
	if nodes[0].Else != 3 || nodes[1].Next != 0 || nodes[2].Next != 4 || nodes[3].Value != 1 {
		t.Fatal(nodes)
	}
}

// Editing a generated step must preserve any valid sharing or early exit.
func TestRuleRoundTripDAG(t *testing.T) {
	random := rand.New(rand.NewPCG(7, 19))
	for trial := 0; trial < 1024; trial++ {
		nodes := make([]gameplay.Node, random.IntN(gameplay.MaxNodes)+1)
		for i := range nodes {
			dst := func() int {
				if i == len(nodes)-1 || random.IntN(3) == 0 {
					return 0
				}
				if random.IntN(2) == 0 {
					return i + 2
				}
				return random.IntN(len(nodes)-i-1) + i + 2
			}
			if random.IntN(2) == 0 {
				nodes[i] = gameplay.Node{Op: gameplay.Flag, Next: dst(), Else: dst()}
			} else {
				nodes[i] = gameplay.Node{Op: gameplay.Move, Axis: i % 3, Value: float32(i) / 3, Next: dst()}
			}
		}
		lines, err := gameplay.Format(nodes)
		must(t, err)
		got, err := gameplay.Compile(lines)
		if err != nil || !slices.Equal(nodes, got) {
			t.Fatalf("trial %d: %s: %v\n%v\n%v", trial, fmt.Sprint(lines), err, nodes, got)
		}
	}
}

func TestEncodeRulesKeepsAuthoredSource(t *testing.T) {
	source := []string{"require flag else rest", "  move x 1 -> end", "rest:    turn y 2"}
	data, err := gameplay.EncodeRules(source)
	must(t, err)
	lines, err := gameplay.Rules(data)
	must(t, err)
	if !slices.Equal(lines, source) {
		t.Fatal(lines)
	}
	for _, bad := range []string{"toggle\r", "move x\n1", "bad\xff: toggle", "require flag else missing"} {
		if _, err := gameplay.EncodeRules([]string{bad}); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestSignalChannels(t *testing.T) {
	nodes, err := gameplay.Compile([]string{"when interact then send 1", "when signal 32 then send 1", "when signal 1 then send 32", "when signal 2 then toggle"})
	must(t, err)
	c := gameplay.SignalChannels(nodes)
	if c.Sends != 1|1<<31 || c.Listens != 3|1<<31 {
		t.Fatalf("send %032b, receive %032b", c.Sends, c.Listens)
	}
}
