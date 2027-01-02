//go:build !js

package render

import (
	"encoding/binary"
	"maps"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/trogonengine/shader/backend"
	"github.com/trogonengine/shader/hlsl"
	"github.com/trogonengine/shader/ir"
	"github.com/trogonengine/shader/msl"
	"github.com/trogonengine/shader/spirv"
	"github.com/trogonengine/shader/valid"
	"github.com/trogonengine/shader/wgsl"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/internal/builtinshader"
	"github.com/trogonengine/trogon/graphics/render/internal/shadertest"
	"github.com/trogonengine/trogon/graphics/render/resources/virtualtexture"
	"github.com/trogonengine/trogon/graphics/render/scene/debugdraw"
)

// Enumerate the renderer's own registered programs, including lazy morph
// variants, and each compute module. Deduplicate by expanded source as
// the renderer does, keeping reproducible names for failures.
func builtinTargetSources(t *testing.T) map[string]string {
	t.Helper()
	r, dev := newRenderer(t, null.Config{Features: gfx.FeatureSubgroupOperations}, Config{})
	defer closeAll(t, r, dev)
	if err := r.registerImpostor(); err != nil {
		t.Fatal(err)
	}
	if err := r.registerMorphs(); err != nil {
		t.Fatal(err)
	}
	if err := r.SetSurfaceDecals(func(gfx.Decal) bool { return true }); err != nil {
		t.Fatal(err)
	}
	if err := r.RegisterVirtualTextures(); err != nil {
		t.Fatal(err)
	}
	if err := r.registerPacked(); err != nil {
		t.Fatal(err)
	}
	if err := r.registerNeuralMaterial(); err != nil {
		t.Fatal(err)
	}
	if _, err := r.CreateCableMaterial(gfx.MaterialParams{Roughness: .6}); err != nil {
		t.Fatal(err)
	}
	lines, err := debugdraw.Register(r)
	if err != nil {
		t.Fatal(err)
	}
	defer lines.Close()
	src := map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(r.cache.programs)) {
		p := r.cache.programs[name]
		if !p.where.builtin && name != virtualtexture.Shader && name != cableShader && name != neuralShader && name != debugdraw.Shader {
			continue
		}
		for mask := uint32(0); mask < 1<<len(p.src.Features); mask++ {
			text, err := preprocess(p.src.WGSL, func(k string) bool {
				if k == "TROGON_IMPOSTOR" {
					return strings.HasSuffix(name, impostorSuffix)
				}
				i := slices.Index(p.src.Features, k)
				return i >= 0 && mask&(1<<i) != 0
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := src[text]; !ok {
				src[text] = variantLabel(name, mask)
			}
		}
	}
	src[deformationShader+streamEffect(new(int)).WGSL] = "mesh.deformation"
	// This variant is generated from a graph and has no fixed program name.
	field, err := surfaceWGSL(&gfx.SurfaceGraph{
		Field: &gfx.SurfaceField{Size: [3]int{24, 32, 16}, Cell: .05, AOReach: 1, ShadowReach: 4, ShadowSlope: .04},
		Nodes: []gfx.PixelNode{{Op: "field_distance"}}, Outputs: map[string]int{"roughness": 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	expanded, err := expand("surface.field", field, nil)
	if err != nil {
		t.Fatal(err)
	}
	shader, err := preprocess(expanded.text, func(string) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	src[shader] = "surface.field"
	for _, file := range []string{
		"cull.wgsl", "hzb.wgsl", "page_request.wgsl", "tile_feedback_compute.wgsl", "rt.wgsl", "effect_compute.wgsl",
		"cluster_compute.wgsl", "light_rank_compute.wgsl", "reference.wgsl", "smoke_compute.wgsl", "neural_decode.wgsl",
		"camera_lod.wgsl", "splat_sort_compute.wgsl", "camera_sort_compute.wgsl", "caster_compute.wgsl", "caster_layers_compute.wgsl",
		"pose_compute.wgsl", "motion_snapshot_compute.wgsl", "pixel_gi.wgsl", "pixel_gi_filter.wgsl", "pixel_gi_carry_compute.wgsl", "caustics_trace.wgsl",
		"path_trace.wgsl", "plume_light.wgsl", "liquid_shade.wgsl", "displace_refit.wgsl",
		"liquid_sim.wgsl", "plume_smoke.wgsl", "caustics_filter.wgsl", "caustic_grid_compute.wgsl",
	} {
		text, _ := builtinFile(file)
		s, err := expand(file, text, nil)
		if err != nil {
			t.Fatal(err)
		}
		text, err = preprocess(s.text, func(string) bool { return false })
		if err != nil {
			t.Fatal(err)
		}
		src[text] = file
		if file == "reference.wgsl" {
			code, err := preprocess(s.text, func(name string) bool { return name == "REFERENCE_CONNECT" || name == lightSwitch })
			if err != nil {
				t.Fatal(err)
			}
			src[code] = file + ".connect"
			code, err = preprocess(s.text, func(name string) bool { return name == "REFERENCE_SKIN" || name == lightSwitch })
			if err != nil {
				t.Fatal(err)
			}
			src[code] = file + ".skin"
		}
		if file == "rt.wgsl" || file == "reference.wgsl" {
			code, err := volumeRaySource(s.text, file == "reference.wgsl", false)
			if err != nil {
				t.Fatal(err)
			}
			src[code] = file + ".volumes"
		}
	}
	return src
}

func moduleBindings(m *ir.Module) map[ir.ResourceBinding]ir.AddressSpace {
	bindings := make(map[ir.ResourceBinding]ir.AddressSpace)
	for _, v := range m.GlobalVariables {
		if v.Binding != nil {
			bindings[*v.Binding] = v.Space
		}
	}
	return bindings
}

// Run the public shader reader and target writers used by the Go HALs.
// The native adapter supplies the layout and invokes the OS compiler;
// those steps are exercised separately by the parity tests.
func TestBuiltinShaderTargets(t *testing.T) {
	sources := builtinTargetSources(t)
	var morphs, skinnedMorphs, stages atomic.Int64
	// The shaders compile side by side. This group ends when all have.
	t.Run("shaders", func(t *testing.T) {
		for text, name := range sources {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				original, _, err := wgsl.Parse(text, wgsl.ParseOptions{})
				if err != nil {
					t.Fatal(err)
				}
				var options valid.Options
				if strings.Contains(text, "enable subgroups;") {
					options.Capabilities = valid.CapSubgroup
				}
				if _, err := valid.Validate(original, options); err != nil {
					t.Fatal(err)
				}
				if options.Capabilities == valid.CapSubgroup {
					// Only Vulkan advertises fragment quad operations. Its HAL
					// consumes the binary directly. The cross-backend reader
					// cannot import GroupNonUniformQuad.
					words, err := builtinshader.Compile(gfx.BackendVulkan, false, text)
					if err != nil || len(words) < 5 || words[1] != 0x10300 {
						t.Fatal("Vulkan subgroup module", err)
					}
					return
				}
				code, err := builtinshader.Compile(gfx.BackendDX12, true, text)
				if err != nil {
					t.Fatal(err)
				}
				metal, err := builtinshader.Compile(gfx.BackendMetal, true, text)
				if err != nil || !slices.Equal(code, metal) {
					t.Fatal("backend inputs differ", err)
				}
				if len(code) == 0 {
					t.Fatal("unexpected WGSL fallback")
				}
				if strings.Contains(name, ".morph") {
					morphs.Add(1)
					if strings.Contains(name, ".skin.morph") {
						skinnedMorphs.Add(1)
					}
				}
				data := make([]byte, 4*len(code))
				for i, w := range code {
					binary.LittleEndian.PutUint32(data[i*4:], w)
				}
				m, _, err := spirv.Parse(data, spirv.ParseOptions{KeepCoordinateSpace: true})
				if err != nil {
					t.Fatal(err)
				}
				if _, err := valid.Validate(m, valid.Options{Capabilities: valid.CapAll}); err != nil {
					t.Fatal(err)
				}
				if !maps.Equal(moduleBindings(original), moduleBindings(m)) {
					t.Fatal("resource bindings changed in SPIR-V")
				}
				if len(m.EntryPoints) == 0 || len(m.EntryPoints) != len(original.EntryPoints) {
					t.Fatal("missing entry points")
				}
				for _, ep := range original.EntryPoints {
					if !slices.ContainsFunc(m.EntryPoints, func(got ir.EntryPoint) bool {
						return ep.Stage == got.Stage && ep.Name == got.Name && (ep.Stage != ir.StageCompute || ep.Workgroup == got.Workgroup)
					}) {
						t.Fatal("stage or workgroup changed", ep.Name)
					}
					selector := &backend.EntryPointSelector{Name: ep.Name, Stage: ep.Stage}
					checkNativeTargets(t, m, selector)
					// Desktop compute defaults to WGSL. Exercise that IR directly
					// as well as the optional SPIR-V round trip.
					if ep.Stage == ir.StageCompute {
						checkNativeTargets(t, original, selector)
					}
					stages.Add(1)
				}
			})
		}
	})
	if skinnedMorphs.Load() == 0 || morphs.Load() == skinnedMorphs.Load() {
		t.Fatal("missing static or skinned morph coverage")
	}
	t.Logf("%d distinct SPIR-V modules including %d morph variants, %d entry points compiled to each target", len(sources), morphs.Load(), stages.Load())
}

// DX12 supplies dispatch dimensions and draw offsets as root constants.
// Our tests use the compiler's default binding map, so reserve the next
// free CBV after all uniform registers in space zero.
func specialConstantsRegister(m *ir.Module) uint32 {
	var next uint32
	for _, v := range m.GlobalVariables {
		if v.Space == ir.SpaceUniform && v.Binding != nil && v.Binding.Group == 0 {
			next = max(next, v.Binding.Binding+1)
		}
	}
	return next
}

func checkNativeTargets(t *testing.T, m *ir.Module, selector *backend.EntryPointSelector) {
	t.Helper()
	bounds := backend.BoundsCheckPolicies{BindingArray: backend.BoundsCheckUnchecked}
	h, hi, err := hlsl.Compile(m, hlsl.Options{
		SpecialConstantsBinding: &hlsl.BindTarget{Register: specialConstantsRegister(m)},
		EntryPoint:              selector, ShaderModel: backend.ShaderModel{Major: 5, Minor: 1},
		BoundsCheckPolicies: bounds,
	})
	if err != nil || hi.EntryPointNames[selector.Name] == "" || !strings.Contains(h, hi.EntryPointNames[selector.Name]) {
		t.Fatalf("HLSL %s: %v", selector.Name, err)
	}
	shadertest.HLSL(t, selector.Stage, hi.EntryPointNames[selector.Name], h)
	s, si, err := msl.Compile(m, msl.Options{
		EntryPoint: selector, LangVersion: msl.Version{Major: 3, Minor: 2},
		BoundsCheckPolicies: bounds,
	})
	if err != nil || si.EntryPointNames[selector.Name] == "" || !strings.Contains(s, si.EntryPointNames[selector.Name]) {
		t.Fatalf("MSL %s: %v", selector.Name, err)
	}
}
