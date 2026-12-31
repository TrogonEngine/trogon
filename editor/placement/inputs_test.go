package placement

import (
	"math"
	"testing"
	"testing/fstest"
)

func TestPlacementInputs(t *testing.T) {
	files := fstest.MapFS{"row.lua": {Data: []byte(Example)}}
	inputs, err := ParseInputs([]byte(`{"count":2,"label":"Lamp","spacing":1.5,"reverse":true}`))
	if err != nil {
		t.Fatal(err)
	}
	p, err := RunWithInputs(t.Context(), files, "row", inputs)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Commands) != 2 || p.Commands[1].Name != "Lamp 2" || string(p.Commands[1].Components["world.transform"]["position"]) != "[-1.5,0,0]" {
		t.Fatal(p.Commands)
	}
	if len(p.Parameters) != 4 || !p.Parameters[0].Integer || p.Parameters[0].Default != float64(4) || p.Parameters[0].Value != float64(2) {
		t.Fatal(p.Parameters)
	}
	for _, bad := range []Inputs{{"count": 1.5}, {"spacing": -1.0}, {"reverse": "false"}, {"count": math.Inf(1)}, {"unknown": true}, {"label": nil}} {
		if _, err := RunWithInputs(t.Context(), files, "row", bad); err == nil {
			t.Error("accepted", bad)
		}
	}
	for _, src := range []string{"[]", "null", `{"nested":{}}`, `{"flag":null}`} {
		if _, err := ParseInputs([]byte(src)); err == nil {
			t.Errorf("accepted %s", src)
		}
	}
	for _, src := range []string{`input("x",true) input("x",false)`, `input("count",5,1,2)`, `input("count",0)`, `input("x",{})`} {
		files["row.lua"].Data = []byte(src + ` place("Test",0,0,0)`)
		if _, err := Run(t.Context(), files, "row"); err == nil {
			t.Error("accepted", src)
		}
	}
}
