//go:build trogon_rayquery && !js

package render

import (
	"strings"
	"testing"

	"github.com/trogonengine/shader/backend"
	"github.com/trogonengine/shader/dxil"
	"github.com/trogonengine/shader/msl"
	"github.com/trogonengine/shader/wgsl"
)

// Compile the renderer's hardware traversal, including the acceleration
// binding and intersection loop, on hosts without DX12 or Metal.
func TestNativeRayTargets(t *testing.T) {
	for _, name := range []string{
		"rt.wgsl", "rt.wgsl.volumes", "reference.wgsl", "reference.wgsl.volumes",
		"reference.wgsl.connect", "reference.wgsl.skin", "caustics_trace.wgsl", "path_trace.wgsl", "pixel_gi.wgsl",
	} {
		t.Run(name, func(t *testing.T) {
			name, volumes := strings.CutSuffix(name, ".volumes")
			name, connect := strings.CutSuffix(name, ".connect")
			name, skin := strings.CutSuffix(name, ".skin")
			text, _ := builtinFile(name)
			src, err := expand(name, text, nil)
			if err != nil {
				t.Fatal(err)
			}
			var code string
			if volumes {
				code, err = volumeRaySource(src.text, name == "reference.wgsl", true)
			} else {
				code, err = preprocess(src.text, func(s string) bool {
					return s == "NATIVE_RAYS" || s == lightSwitch || connect && s == "REFERENCE_CONNECT" || skin && s == "REFERENCE_SKIN"
				})
				code = nativeRayPrefix + code
			}
			if err != nil {
				t.Fatal(err)
			}
			m, _, err := wgsl.Parse(code, wgsl.ParseOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if len(m.EntryPoints) == 0 {
				t.Fatal("missing entry")
			}
			var found bool
			for _, ep := range m.EntryPoints {
				sel := &backend.EntryPointSelector{Name: ep.Name, Stage: ep.Stage}
				metal, _, err := msl.Compile(m, msl.Options{EntryPoint: sel, LangVersion: msl.Version{Major: 3, Minor: 2}})
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(metal, "intersection_query") && strings.Contains(metal, ".next()") {
					found = true
				}
				blob, _, err := dxil.Compile(m, dxil.Options{EntryPoint: sel, ShaderModel: backend.ShaderModel{Major: 6, Minor: 5},
					SpecialConstantsBinding: &dxil.BindTarget{Register: specialConstantsRegister(m)},
					BoundsCheckPolicies:     backend.BoundsCheckPolicies{BindingArray: backend.BoundsCheckUnchecked}})
				if err != nil {
					t.Fatal(err)
				}
				if err := dxil.Validate(blob, dxil.ValidateBitcode); err != nil {
					t.Fatal(err)
				}
			}
			if !found {
				t.Fatal("MSL lacks native traversal")
			}
		})
	}
}
