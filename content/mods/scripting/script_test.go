package scripting_test

import (
	"strings"
	"testing"

	"github.com/trogonengine/trogon/content/mods/scripting"
)

func TestAtomicHandler(t *testing.T) {
	api := scripting.API{"step": {"input": {ReadOnly: true}, "speed": {Min: 1, Max: 8}}}
	p, err := scripting.Compile([]byte("func step(){ speed = 2; speed = 12 / input }"), api)
	if err != nil {
		t.Fatal(err)
	}
	state := scripting.Values{"input": 0, "speed": 4}
	if err := p.Emit("step", state); err == nil || state["speed"] != 4 {
		t.Fatal("failed handler changed state")
	}
	state["input"] = 1
	if err := p.Emit("step", state); err != nil || state["speed"] != 8 {
		t.Fatalf("bounds: %v %v", state, err)
	}
	for _, src := range []string{"func step(){input=1}", "func step(){for{}}", strings.Repeat(" ", scripting.MaxBytes+1) + "func step(){}"} {
		if _, err := scripting.Compile([]byte(src), api); err == nil {
			t.Fatal("accepted invalid program")
		}
	}
}

func BenchmarkTickHandler(b *testing.B) {
	api := scripting.API{"tick": {"hood": {ReadOnly: true}, "oil": {Min: 0, Max: 4500}, "speed": {Min: 0, Max: 32}}}
	p, err := scripting.Compile([]byte("func tick(){speed=17; if hood {speed=9} else if oil>0 {oil=oil-1}}"), api)
	if err != nil {
		b.Fatal(err)
	}
	v := scripting.Values{"oil": 4500, "speed": 0, "hood": 0}
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		v["hood"] = float64(i % 2)
		v["oil"] = 4500
		if err := p.Emit("tick", v); err != nil {
			b.Fatal(err)
		}
	}
}

// The frame belongs to one call. The returned requests belong to the caller.
func TestFrameIsolation(t *testing.T) {
	p, err := scripting.CompileActions([]byte(`func step() {
        speed = input
        if subject("kit:npc") { give("kit:coin", input) }
    }`), numericAPI, scripting.Actions{"give": {Target: "item", Min: 1, Max: 8}}, func(id, kind string) bool {
		return id == "kit:coin" && kind == "item" || id == "kit:npc" && kind == ""
	})
	if err != nil {
		t.Fatal(err)
	}
	for n := 1; n <= 8; n++ {
		t.Run(string(rune('0'+n)), func(t *testing.T) {
			t.Parallel()
			v := scripting.Values{"input": float64(n), "speed": 0}
			first, err := p.RunAt("step", "kit:npc", v, nil)
			if err != nil || len(first) != 1 {
				t.Fatal(first, err)
			}
			for i := range 100 {
				v["input"] = float64(i%8 + 1)
				subject := ""
				if i%2 != 0 {
					subject = "kit:npc"
				}
				req, err := p.RunAt("step", subject, v, nil)
				if err != nil || len(req) != i%2 || v["speed"] != v["input"] || first[0].Value != float64(n) {
					t.Fatal(i, first, req, v, err)
				}
			}
		})
	}
}
