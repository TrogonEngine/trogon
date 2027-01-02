package scripting_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/content/mods/scripting"
)

func TestScriptLocations(t *testing.T) {
	for _, tc := range []struct {
		name, source, contains string
		line, column           int
	}{
		{"syntax", "func update( {", "expected", 1, 14},
		{"field", "func update() {\n    x = missing + 2\n}", "unknown field", 2, 9},
		{"readonly", "func update() {\n if x {\n  dt = 2\n }\n}", "cannot write", 3, 3},
		{"helper", "func f(v number) number {\n  return v / 0\n}\nfunc update(){x=f(x)}", "division by zero", 2, 12},
		{"helper local", "func f(v number) number {\n  return bad\n}\nfunc update(){x=f(x)}", "unknown field", 2, 10},
		{"compound", "//line not-this-file:90\nfunc update(){\n x /= 0\n}", "division by zero", 3, 4},
		{"first failure", "func update(){\n x = snap(1,0)\n y = 1 / 0\n}", "snap step", 2, 6},
		{"bounds", "func update(){\n z = clamp(1,3,2)\n}", "bounds", 2, 6},
		{"initializer", "var base = 1 + 1\nfunc update(){}", "numeric initializer", 1, 12},
	} {
		t.Run(tc.name, func(t *testing.T) {
			script, err := scripting.CompileEntity([]byte(tc.source))
			if err == nil {
				var pos [3]float32
				e, initErr := script.Attach(&pos)
				if initErr != nil {
					t.Fatal(initErr)
				}
				err = e.Update(&pos, time.Second)
				if pos != [3]float32{} {
					t.Fatal("failed handler wrote the transform", pos)
				}
			}
			where, ok := errors.AsType[*scripting.SourceError](err)
			if !ok || where.Line != tc.line || where.Column != tc.column || !strings.Contains(err.Error(), tc.contains) {
				t.Fatalf("want %d:%d %q, got %v", tc.line, tc.column, tc.contains, err)
			}
		})
	}
}

func TestActionErrorLocation(t *testing.T) {
	p, err := scripting.CompileActions([]byte(`func step(){
 speed = 3
 give("kit:coin", 1)
 give("kit:coin", 0)
}`), numericAPI, scripting.Actions{"give": {Target: "item", Min: 1, Max: 8}}, func(string, string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	v := scripting.Values{"input": 2, "speed": 0}
	requests, err := p.Run("step", v, nil)
	at, ok := errors.AsType[*scripting.SourceError](err)
	if !ok || at.Line != 4 || at.Column != 2 || len(requests) != 0 || v["speed"] != 0 {
		t.Fatal(requests, v, err)
	}
}
