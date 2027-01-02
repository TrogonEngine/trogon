//go:build !js

package render

import (
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/shader/backend"
	"github.com/trogonengine/shader/dxil"
	"github.com/trogonengine/shader/ir"
	"github.com/trogonengine/shader/msl"
	"github.com/trogonengine/shader/valid"
	"github.com/trogonengine/shader/wgsl"
)

// These checks compile shaders without opening a GPU device. Exercise both
// traversal paths even when the host backend was built without ray queries.
func TestRayDispatch(t *testing.T)      { checkRayTargets(t, false) }
func TestNativeRayTargets(t *testing.T) { checkRayTargets(t, true) }

func checkRayTargets(t *testing.T, native bool) {
	for _, target := range []struct {
		label   string
		entries []string
	}{
		{"rt.wgsl", []string{"cs_trace"}},
		{"rt.wgsl.lights", []string{"cs_trace"}},
		{"rt.wgsl.volumes", []string{"cs_trace"}},
		{"reference.wgsl", []string{"cs_reference"}},
		{"reference.wgsl.volumes", []string{"cs_reference"}},
		{"reference.wgsl.connect", []string{"cs_reference"}},
		{"reference.wgsl.skin", []string{"cs_reference"}},
		{"caustics_trace.wgsl", []string{"cs_photons"}},
		{"path_trace.wgsl", []string{"cs_direct", "cs_path"}},
		{"pixel_gi.wgsl", []string{"cs_indirect"}},
		{"pixel_gi.wgsl.lights", []string{"cs_indirect"}},
	} {
		t.Run(target.label, func(t *testing.T) {
			name, lights := strings.CutSuffix(target.label, ".lights")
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
				code, err = volumeRaySource(src.text, name == "reference.wgsl", native)
			} else {
				extras := lights || name != "rt.wgsl" && name != "pixel_gi.wgsl"
				code, err = preprocess(src.text, func(s string) bool {
					return native && s == "NATIVE_RAYS" || extras && s == lightSwitch || connect && s == "REFERENCE_CONNECT" || skin && s == "REFERENCE_SKIN"
				})
				if native {
					code = nativeRayPrefix + code
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			m, _, err := wgsl.Parse(code, wgsl.ParseOptions{})
			if err != nil {
				t.Fatal(err)
			}
			info, err := valid.Validate(m, valid.Options{Capabilities: valid.CapAll})
			if err != nil {
				t.Fatal(err)
			}
			// Other modules include rt.wgsl. A working cs_trace must not mask
			// a broken or missing entry selected by the actual pipeline.
			for _, entry := range target.entries {
				checkRayDispatch(t, m, info, entry, native, volumes)
			}
			if !native {
				return
			}
			for _, ep := range m.EntryPoints {
				sel := &backend.EntryPointSelector{Name: ep.Name, Stage: ep.Stage}
				metal, _, err := msl.Compile(m, msl.Options{EntryPoint: sel, LangVersion: msl.Version{Major: 3, Minor: 2}})
				if err != nil {
					t.Fatal(err)
				}
				if slices.Contains(target.entries, ep.Name) && (!strings.Contains(metal, "intersection_query") || !strings.Contains(metal, ".next()")) {
					t.Errorf("%s: MSL lacks native traversal", ep.Name)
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
		})
	}
}

func checkRayDispatch(t *testing.T, m *ir.Module, info valid.ModuleInfo, entry string, native, volumes bool) {
	t.Helper()
	i := slices.IndexFunc(m.EntryPoints, func(ep ir.EntryPoint) bool {
		return ep.Name == entry && ep.Stage == ir.StageCompute
	})
	if i < 0 {
		t.Fatalf("missing compute entry %s", entry)
	}
	want := [3]uint32{8, 8, 1}
	if entry == "cs_photons" {
		want = [3]uint32{causticGroup, 1, 1}
	}
	if got := m.EntryPoints[i].Workgroup; got != want {
		t.Errorf("%s: workgroup %v, want %v", entry, got, want)
	}
	// Check transitive reads, not just declarations shared by every entry.
	read := func(name string, group, binding uint32) {
		t.Helper()
		for j, v := range m.GlobalVariables {
			if v.Name == name && v.Binding != nil && v.Binding.Group == group && v.Binding.Binding == binding &&
				info.EntryPoints[i].GlobalUses[j]&valid.GlobalUseRead != 0 {
				return
			}
		}
		t.Errorf("%s: missing read of %s at group %d binding %d", entry, name, group, binding)
	}
	sceneGroup := uint32(2)
	if volumes {
		read("plume_pool", 2, 1)
		sceneGroup++
	}
	if native {
		read("ray_scene", sceneGroup, 0)
	} else {
		read("tlas_nodes", 1, 3)
		read("blas_nodes", 1, 1)
	}
}
