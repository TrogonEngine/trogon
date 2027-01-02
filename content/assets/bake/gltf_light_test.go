package bake_test

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

func TestImportPunctualLights(t *testing.T) {
	// A light rig needs no meshes or buffers. The parent appears after
	// its children in the file, and two instances share a definition.
	src := []byte(`{
		"asset":{"version":"2.0"},
		"extensionsUsed":["KHR_lights_punctual"],
		"extensionsRequired":["KHR_lights_punctual"],
		"extensions":{"KHR_lights_punctual":{"lights":[
			{"type":"point","name":"bulb"},
			{"type":"spot","color":[0.25,0.5,1],"intensity":52,"range":300,"spot":{"innerConeAngle":0.2,"outerConeAngle":0.6}},
			{"type":"directional","intensity":0},
			{"type":"spot","spot":{}}
		]}},
		"scene":0,"scenes":[{"nodes":[2,4,5]}],
		"nodes":[
			{"name":"left","translation":[100,0,0],"extensions":{"KHR_lights_punctual":{"light":0}}},
			{"name":"key","matrix":[0,0,-2,0,0,2,0,0,2,0,0,0,0,200,0,1],"extensions":{"KHR_lights_punctual":{"light":1}}},
			{"name":"rig","children":[0,1,3],"translation":[0,0,400],"scale":[3,3,3]},
			{"name":"right","translation":[-100,0,0],"extensions":{"KHR_lights_punctual":{"light":0}}},
			{"rotation":[0,1,0,0],"extensions":{"KHR_lights_punctual":{"light":2}}},
			{"extensions":{"KHR_lights_punctual":{"light":3}}},
			{"name":"outside","extensions":{"KHR_lights_punctual":{"light":0}}}
		]
	}`)
	in := bake.NewImportContext("rig.gltf", testGUID, src, []byte(`{"scale":0.01}`), assets.Limits{}, nil)
	if err := (bake.GLTFImporter{}).Import(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	if len(in.Outputs()) != 1 || len(in.Warnings()) != 0 {
		t.Fatalf("got %d assets, warnings %v", len(in.Outputs()), in.Warnings())
	}
	nodes := decoded(t, in)[""].(*assets.Model).Nodes
	if len(nodes) != 6 || nodes[0].Light != nil || nodes[0].Translation[2] != 4 || nodes[0].Scale[0] != 3 {
		t.Fatalf("unexpected hierarchy %+v", nodes)
	}
	white := [3]float32{1, 1, 1}
	point := assets.ModelLight{Kind: assets.ModelLightPoint, Name: "bulb", Color: white, Intensity: 1}
	for i, want := range []assets.ModelLight{
		point,
		{Kind: assets.ModelLightSpot, Color: [3]float32{0.25, 0.5, 1}, Intensity: 52, Range: 3, Inner: 0.2, Outer: 0.6},
		point,
		{Kind: assets.ModelLightDirectional, Color: white, Intensity: 0},
		{Kind: assets.ModelLightSpot, Color: white, Intensity: 1, Outer: math.Pi / 4},
	} {
		if got := nodes[i+1].Light; got == nil || *got != want {
			t.Errorf("node %d light %+v, want %+v", i+1, got, want)
		}
	}
	if nodes[1].Parent != 0 || nodes[1].Translation[0] != 1 || nodes[3].Parent != 0 || nodes[3].Translation[0] != -1 {
		t.Errorf("point light transforms %+v %+v", nodes[1], nodes[3])
	}
	s := float32(math.Sqrt2 / 2)
	if n := nodes[2]; n.Parent != 0 || n.Translation[1] != 2 || n.Scale[0] != 2 || !nearQuat(n.Rotation, [4]float32{0, s, 0, s}) {
		t.Errorf("spot transform %+v", n)
	}
	if n := nodes[4]; n.Parent != -1 || n.Rotation != [4]float32{0, 1, 0, 0} {
		t.Errorf("directional transform %+v", n)
	}
}

func TestImportLightOnMesh(t *testing.T) {
	src := cubeWith(t, func(d map[string]any) {
		d["extensionsUsed"] = []string{"KHR_lights_punctual"}
		d["extensions"] = map[string]any{"KHR_lights_punctual": map[string]any{"lights": []any{map[string]any{"type": "point"}}}}
		at(d, "nodes", 1)["extensions"] = map[string]any{"KHR_lights_punctual": map[string]any{"light": 0}}
	})
	in, err := importBytes(t, "lamp.glb", src, nil)
	if err != nil {
		t.Fatal(err)
	}
	n := decoded(t, in)[""].(*assets.Model).Nodes[1]
	if n.Light == nil || n.Light.Kind != assets.ModelLightPoint || n.Mesh.IsZero() || len(in.Warnings()) != 0 {
		t.Fatalf("mesh node %+v, warnings %v", n, in.Warnings())
	}
}

const pointLightGLTF = `{"asset":{"version":"2.0"},"extensions":{"KHR_lights_punctual":{"lights":[{"type":"point"}]}},"nodes":[{"extensions":{"KHR_lights_punctual":{"light":0}}}]}`

func TestImportInvalidPunctualLights(t *testing.T) {
	for _, tc := range []struct{ name, old, replacement string }{
		{"empty", `{"type":"point"}`, ``},
		{"null", `{"type":"point"}`, `null`},
		{"unknown", `"point"`, `"rect"`},
		{"negative", `"light":0`, `"light":-1`},
		{"missing", `"light":0`, ``},
		{"out of bounds", `"light":0`, `"light":1`},
		{"missing table", `"extensions":{"KHR_lights_punctual":{"lights":[{"type":"point"}]}},`, ``},
		{"bad color", `"point"`, `"point","color":[2,0,1]`},
		{"short color", `"point"`, `"point","color":[1,0]`},
		{"negative intensity", `"point"`, `"point","intensity":-1`},
		{"overflow", `"point"`, `"point","intensity":1e100`},
		{"zero range", `"point"`, `"point","range":0`},
		{"directional range", `"point"`, `"directional","range":1`},
		{"missing spot", `"point"`, `"spot"`},
		{"unexpected cone", `"point"`, `"point","spot":{}`},
		{"negative inner", `"point"`, `"spot","spot":{"innerConeAngle":-1,"outerConeAngle":1}`},
		{"zero outer", `"point"`, `"spot","spot":{"outerConeAngle":0}`},
		{"large outer", `"point"`, `"spot","spot":{"outerConeAngle":2}`},
		{"invalid unused", `"point"`, `"point"},{"type":"spot"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := []byte(strings.Replace(pointLightGLTF, tc.old, tc.replacement, 1))
			in, err := importBytes(t, "invalid.gltf", src, nil)
			if !errors.Is(err, assets.ErrCorrupt) || !strings.Contains(err.Error(), "light") || len(in.Outputs()) != 0 {
				t.Fatalf("expected a corrupt light before emitting any assets, got %v", err)
			}
		})
	}
}

// Blender writes equal angles for a spot light with a hard edge.
func TestImportHardSpotLight(t *testing.T) {
	for inner, warnings := range map[string]int{"0.39269909262657166": 0, "0.5": 1} {
		src := strings.Replace(pointLightGLTF, `"point"`, `"spot","spot":{"innerConeAngle":`+inner+`,"outerConeAngle":0.39269909262657166}`, 1)
		in, err := importBytes(t, "spot.gltf", []byte(src), nil)
		if err != nil {
			t.Fatal(err)
		}
		outer := float32(0.39269909262657166)
		l := decoded(t, in)[""].(*assets.Model).Nodes[0].Light
		if l.Outer != outer || l.Inner != math.Nextafter32(outer, 0) || len(in.Warnings()) != warnings {
			t.Errorf("inner angle %s: %+v, warnings %q", inner, l, in.Warnings())
		}
	}
}

func TestImportPunctualLightLimits(t *testing.T) {
	src := []byte(`{"asset":{"version":"2.0"},"extensions":{"KHR_lights_punctual":{"lights":[{"type":"point","name":"lamp"},{"type":"spot","spot":{}}]}}}`)
	lim := assets.DefaultLimits()
	lim.MaxGLTFElements = 1
	in := bake.NewImportContext("rig.gltf", testGUID, src, nil, lim, nil)
	if err := (bake.GLTFImporter{}).Import(context.Background(), in); !errors.Is(err, assets.ErrLimit) {
		t.Fatalf("light count: %v", err)
	}
	lim = assets.DefaultLimits()
	lim.MaxStringBytes = 3
	in = bake.NewImportContext("rig.gltf", testGUID, src, nil, lim, nil)
	if err := (bake.GLTFImporter{}).Import(context.Background(), in); !errors.Is(err, assets.ErrLimit) {
		t.Fatalf("light name: %v", err)
	}
	// One name in the source expands to one per instance in the baked model.
	const node = `{"extensions":{"KHR_lights_punctual":{"light":0}}}`
	rig := strings.Replace(pointLightGLTF, node, node+","+node, 1)
	rig = strings.Replace(rig, `"point"`, `"point","name":"`+strings.Repeat("a", 512)+`"`, 1)
	lim = assets.DefaultLimits()
	lim.MaxFileBytes = int64(len(rig))
	in = bake.NewImportContext("rig.gltf", testGUID, []byte(rig), nil, lim, nil)
	if err := (bake.GLTFImporter{}).Import(context.Background(), in); !errors.Is(err, assets.ErrLimit) {
		t.Fatalf("instanced names: %v", err)
	}
}
