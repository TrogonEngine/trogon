package proposal

import (
	"encoding/json/v2"
	"math"
	"strings"
	"testing"
)

func exampleRequest() Request {
	return Request{Prompt: "Raise the light.", Entity: Entity{
		Name: "Luz", Position: [3]float32{1, 2, 3}, Rotation: [3]float32{0, -90, 0}, Scale: [3]float32{1, 1, 1},
	}}
}

const examplePlan = `{"alternatives":[{"title":"Higher","rationale":"Raise the light.","position":[1,4,3]},{"title":"Rotate","rationale":"Aim left.","name":"Luz da sala","rotation":[0,-30,0],"scale":[2,2,2]}]}`

func TestIndependentAlternatives(t *testing.T) {
	r := exampleRequest()
	p, err := Parse([]byte(examplePlan), r)
	if err != nil {
		t.Fatal(err)
	}
	for i, a := range p.Alternatives {
		got := a.ApplyTo(r.Entity)
		want := r.Entity
		switch i {
		case 0:
			want.Position[1] = 4
		case 1:
			want.Rotation[1] = -30
			want.Name = "Luz da sala"
			want.Scale = [3]float32{2, 2, 2}
		}
		if got != want {
			t.Errorf("alternative %d: got %+v, want %+v", i, got, want)
		}
	}
	b, err := json.Marshal(p)
	if err != nil || string(b) != examplePlan {
		t.Fatalf("roundtrip = %q %v", b, err)
	}
}

func TestRejectInvalidPlan(t *testing.T) {
	r := exampleRequest()
	const edit = `{"title":"Try","rationale":"Why","position":[1,4,3]}`
	wrap := func(s string) string { return `{"alternatives":[` + s + `]}` }
	const original = `"position":[1,4,3]`
	for _, field := range []string{
		`"name":" "`, `"name":"Luz"`, `"scale":[0,1,1]`, `"position":[1,2,3]`,
		`"rotation":[360,-90,360]`, `"rotation":[0,361,0]`, `"position":[0,1e50,0]`,
		`"position":[0,null,1]`, `"position":[1,2]`, `"position":[1,2,3,4]`,
		`"position":[1,4,3],"name":null`, `"position":[1,"2",3]`, `"position":[2,2,2],"commands":[]`,
		`"Position":[1,4,3]`, `"name":"x","name":"y"`, `"name":"x\u202EY"`,
		`"name":"x\u0000Y"`, `"name":"` + strings.Repeat("a", 129) + `"`, `"name":"` + strings.Repeat("道", 86) + `"`,
	} {
		input := wrap(strings.ReplaceAll(edit, original, field))
		if _, err := Parse([]byte(input), r); err == nil {
			t.Errorf("accepted %s", input)
		}
	}
	for _, bad := range []string{"null", "{}", wrap(""), wrap("null"), wrap(edit + "," + edit),
		wrap(strings.Repeat(edit+",", 3) + edit), wrap(edit) + wrap(edit), strings.Repeat(" ", MaxPlanBytes) + wrap(edit),
		`{"extra":1,"alternatives":[` + edit + `]}`, wrap(`{"title":"foo","rationale":"fine"}`),
		strings.ReplaceAll(wrap(edit), "Try", ""), strings.ReplaceAll(wrap(edit), "Why", ""),
	} {
		if _, err := Parse([]byte(bad), r); err == nil {
			t.Error("accepted invalid proposal")
		}
	}
}

func TestValidateProgrammaticEdits(t *testing.T) {
	r := exampleRequest()
	for _, x := range []float32{float32(math.NaN()), float32(math.Inf(-1)), 1e9} {
		a := Alternative{Title: "Test", Rationale: "Move.", Position: &[3]float32{x, 1, 2}}
		if err := a.Validate(r.Entity); err == nil {
			t.Errorf("accepted %g", x)
		}
	}
	r.Entity.Position[1] = float32(math.NaN())
	if _, err := Brief(r); err == nil {
		t.Error("accepted nonfinite input")
	}
	r = exampleRequest()
	r.Prompt = strings.Repeat("ç", MaxPrompt)
	if _, err := Brief(r); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{r.Prompt + "!", "", "  ", "x\x00", "\xff"} {
		r.Prompt = bad
		if _, err := Brief(r); err == nil {
			t.Error("accepted invalid prompt")
		}
	}
}
