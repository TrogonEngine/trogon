package module_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project/module"
)

func example() module.Page {
	return module.Page{ID: "sample.audio", Label: "Sound", ApplyAt: "Next Play", Fields: []module.Field{
		{ID: "active", Label: "Enable sound", Default: false, Options: []module.Option{{Value: false}, {Value: true}}},
		{ID: "quality", Label: "Quality", Default: "low", Requires: "active", PerPlatform: true, Options: []module.Option{{Value: "low"}, {Value: "high"}}},
	}}
}
func TestSchemaAndResolution(t *testing.T) {
	p := example()
	if err := p.Check(); err != nil {
		t.Fatal(err)
	}
	var v module.Values
	if err := p.Set(&v, "quality", "high"); err != nil {
		t.Fatal(err)
	}
	base := module.Layer{Source: "Project", Values: v}
	got, err := p.Resolve(base)
	if err != nil || got["quality"].Enabled || got["quality"].Value != "high" {
		t.Fatal(got, err)
	}
	overrides := module.Values{p.ID: json.RawMessage(`{"active":true}`)}
	got, err = p.Resolve(base, module.Layer{Source: "Launch", Values: overrides})
	if err != nil || !got["quality"].Enabled || got["quality"].Source != "Project" || got["active"].Source != "Launch" {
		t.Fatal(got, err)
	}
	if _, err = p.Resolve(module.Layer{Platform: true, Values: overrides}); err == nil {
		t.Fatal("platform changed a non-platform switch")
	}
	prior := v.Clone()
	for _, input := range []any{"unknown", true, 1, []string{}} {
		if p.Set(&v, "quality", input) == nil || !reflect.DeepEqual(v, prior) {
			t.Fatal("accepted", input)
		}
	}
	for _, body := range []string{`{"active":1}`, `{"active":null}`, `{"quality":"ultra"}`, `null`, `[]`} {
		if _, err := p.Resolve(module.Layer{Values: module.Values{p.ID: json.RawMessage(body)}}, base); err == nil {
			t.Fatal("accepted", body)
		}
	}
}
func TestInvalidSchema(t *testing.T) {
	for i, change := range []func(*module.Page){
		func(p *module.Page) { p.ID = "../invalid" },
		func(p *module.Page) { p.Fields[0].Options[0].Value = "false" },
		func(p *module.Page) { p.Fields[1].Default = "bad" },
		func(p *module.Page) { p.Fields[0].Requires = "active" },
		func(p *module.Page) { p.Fields[1].Requires = "missing" },
		func(p *module.Page) { p.Fields[1].ID = "active" },
		func(p *module.Page) { p.Fields[0].Options[0].Label = "On" },
	} {
		p := example()
		change(&p)
		if p.Check() == nil {
			t.Fatal("accepted schema", i)
		}
	}
}
