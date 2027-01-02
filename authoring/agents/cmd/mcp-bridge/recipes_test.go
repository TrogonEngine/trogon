package main

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

func TestPreviewSchemaAndPermissions(t *testing.T) {
	fields := make(map[string]map[string]json.RawMessage)
	for _, r := range lightingRecipes {
		for _, o := range r.objects {
			for component, props := range o.components() {
				if fields[component] == nil {
					fields[component] = map[string]json.RawMessage{}
				}
				for k := range props {
					fields[component][k] = json.RawMessage(`{"x-god3-class":"authored"}`)
				}
			}
		}
	}
	var schema []feature
	for key, props := range fields {
		schema = append(schema, feature{Name: key, Fields: props})
	}
	ms := agent.Methods()
	check := func(methods []agent.MethodInfo, want ...string) {
		t.Helper()
		if got := recipeNames(matchingRecipes(methods, schema)); !slices.Equal(got, want) {
			t.Fatalf("advertised %v, want %v", got, want)
		}
	}
	without := func(name string) []agent.MethodInfo {
		return slices.DeleteFunc(slices.Clone(ms), func(m agent.MethodInfo) bool { return m.Name == name })
	}
	check(ms, "god-rays", "warm-lamp", "palm-uplight")
	check(nil)
	check(without(agent.MethodCmdBatch))
	check(without(agent.MethodSchemaComponents))
	check(without(agent.MethodEntityFind), "warm-lamp", "palm-uplight")
	check(append(slices.Clone(ms), agent.MethodInfo{Name: previewMethod}))
	delete(fields["gfx.fog"], "sun_shafts")
	check(ms, "warm-lamp", "palm-uplight")
	fields["gfx.light"]["inner"] = json.RawMessage(`{"x-god3-class":"authored","readOnly":true}`)
	check(ms, "warm-lamp")
	fields["world.transform"]["rotation"] = json.RawMessage(`{"x-god3-class":"derived"}`)
	check(ms)
}

func TestPreviewRejectsInvalidInputsBeforeEngineCall(t *testing.T) {
	b := &bridge{}
	for _, raw := range []string{
		`{"recipe":"warm-lamp"}`,
		`{"world":"edit:room1","recipe":"warm-lamp","commands":[]}`,
		`{"world":"edit:room1","recipe":"warm-lamp","dry_run":false}`,
		`{"world":"edit:room1","recipe":"warm-lamp","position":[1,2]}`,
		`{"world":"edit:room1","recipe":"warm-lamp","position":[1,null,2]}`,
		`{"world":"edit:room1","recipe":"warm-lamp","position":[1,2,3,4]}`,
		`{"world":"edit:room1","recipe":"warm-lamp","position":[1,2,1e99]}`,
		`{"world":"<world>","recipe":"god-rays"}`,
	} {
		var args map[string]json.RawMessage
		if err := json.Unmarshal([]byte(raw), &args); err != nil {
			t.Fatal(err)
		}
		if _, err := b.preview(nil, args); err == nil || err.Code != agent.CodeInvalidParams {
			t.Fatal(raw, err)
		}
	}
}
