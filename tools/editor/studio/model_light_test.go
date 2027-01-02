package studio

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

func TestModelLightPlacement(t *testing.T) {
	s, _ := libraryStudio(t, map[string][]byte{"rig.gltf": []byte(`{
		"asset":{"version":"2.0"},
		"extensionsUsed":["KHR_lights_punctual"],
		"extensions":{"KHR_lights_punctual":{"lights":[
			{"type":"directional","color":[0.5,1,0.25],"intensity":4},
			{"name":"beam","type":"spot","color":[1,0.5,0],"intensity":2,"range":12,"spot":{"innerConeAngle":0.2,"outerConeAngle":0.4}},
			{"type":"point","intensity":0}
		]}},
		"scenes":[{"nodes":[0]}],
		"nodes":[
			{"name":"stand","children":[1,2,3]},
			{"name":"day","rotation":[0,1,0,0],"extensions":{"KHR_lights_punctual":{"light":0}}},
			{"translation":[1,0,2],"extensions":{"KHR_lights_punctual":{"light":1}}},
			{"name":"bulb","extensions":{"KHR_lights_punctual":{"light":2}}}
		]
	}`)})
	m, err := s.library.model(t.Context(), "rig.gltf")
	if err != nil {
		t.Fatal(err)
	}
	st, _ := world.StoreOf(s.view.w)
	readSun := func() gfx.Sun { return *st.Get(s.view.light, gfx.SunComponentID).(*gfx.Sun) }
	base, before := readSun(), len(s.nodes)
	if err := s.addModel(s.scene, "rig", m, vec{1, 2, 3}); err != nil {
		t.Fatal(err)
	}
	if err := s.view.sync(&s.session); err != nil {
		t.Fatal(err)
	}
	if got := readSun(); got.Color != (vec{2, 4, 1}) || got.Ambient != 0 {
		t.Fatalf("sun %+v", got)
	}
	if dir := st.Get(s.view.light, world.TransformComponentID).(*world.Transform).Rotation.Rotate(vec{0, 0, -1}); dir != (vec{0, 0, 1}) {
		t.Fatalf("sun direction %v", dir)
	}
	seen := 0
	for i, n := range s.nodes {
		switch n.name {
		case "beam":
			if n.pose.Position != (vec{2, 2, 5}) || n.light == nil || n.light.Type != uint8(gfx.LightSpot) || n.light.Inner != .2 || n.light.Outer != .4 || n.light.Range != 12 || n.light.Intensity != 2 || n.light.Color != (vec{1, .5, 0}) {
				t.Fatalf("placed spot %+v, %+v", n.pose, n.light)
			}
			if got := st.Get(s.view.cubes[i], gfx.SceneLightComponentID).(*gfx.SceneLight); *got != *n.light {
				t.Fatal("spot preview differs from document")
			}
			seen++
		case "bulb":
			if n.light == nil || n.light.Range != 0 || n.light.Intensity != 0 {
				t.Fatalf("point %+v", n.light)
			}
			seen++
		}
	}
	if seen != 2 {
		t.Fatalf("found %d local lights", seen)
	}
	if err := s.addModel(s.scene, "copy", m, vec{}); err == nil {
		t.Fatal("allowed a second sun")
	}
	s.execute(platform.KeyZ, true)
	if err := s.view.sync(&s.session); err != nil {
		t.Fatal(err)
	}
	if len(s.nodes) != before || readSun() != base {
		t.Fatalf("undo left %d nodes, sun %+v", len(s.nodes), readSun())
	}
	m.Nodes = append(m.Nodes, m.Nodes[1])
	if err := s.addModel(s.scene, "two suns", m, vec{}); err == nil || len(s.nodes) != before {
		t.Fatal("accepted a model with two suns")
	}
}
