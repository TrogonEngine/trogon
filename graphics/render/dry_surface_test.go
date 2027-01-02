package render

import (
	"slices"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
)

func TestDrySurfaceKey(t *testing.T) {
	basic := gfx.PipelineKey{Shader: LitShader, Features: litBasic}
	extras, variable, custom := basic, basic, basic
	extras.Lighting = 1
	variable.ShadingRate = true
	custom.Shader = "custom"
	for _, tc := range []struct {
		name          string
		key           gfx.PipelineKey
		climate       [4]float32
		patch         float32
		disabled, dry bool
	}{
		{name: "plain", key: basic, dry: true},
		{name: "disabled", key: basic, disabled: true},
		{name: "time", key: basic, climate: [4]float32{3: 12}, dry: true},
		{name: "wet", key: basic, climate: [4]float32{0: .1}},
		{name: "snow", key: basic, climate: [4]float32{1: .1}},
		{name: "puddles", key: basic, climate: [4]float32{2: .1}},
		{name: "below patch threshold", key: basic, patch: 1, dry: true},
		{name: "at patch threshold", key: basic, patch: 2},
		{name: "custom shader", key: custom},
		{name: "full shader", key: gfx.PipelineKey{Shader: LitShader}},
		{name: "light extras", key: extras},
		{name: "shading rate", key: variable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := Renderer{drySurfaces: !tc.disabled, batches: []batch{{}}}
			r.defMat.lit = tc.key
			r.frame.Climate = tc.climate
			r.frame.GroundPatch[3] = tc.patch
			if got := r.dryOpaque(); got != tc.dry {
				t.Fatalf("dry = %v, want %v", got, tc.dry)
			}
		})
	}
}

func TestDrySurfaceLayouts(t *testing.T) {
	r, d := newRenderer(t, null.Config{}, Config{AntiAliasing: AAMSAA4x})
	defer closeAll(t, r, d)
	r.drySurfaces = true
	k := r.defMat.lit
	k.Lighting = dryLighting
	r.morphs.registered, r.morphs.rigid, r.morphs.skinned = true, true, true
	keys := r.BuiltinKeys()
	for _, rigid := range []gfx.PipelineKey{k, multisampled(k, true)} {
		for _, layout := range []gfx.PipelineKey{rigid, r.skinKey(rigid), r.morphKey(rigid, false), r.morphKey(rigid, true)} {
			if layout.Lighting != dryLighting || !slices.Contains(keys, layout) {
				t.Errorf("missing dry prewarm for %s, samples=%d", layout.Shader, layout.SampleCount)
			}
			layout.Lighting = 0
			if !slices.Contains(keys, layout) {
				t.Errorf("missing fallback for %s, samples=%d", layout.Shader, layout.SampleCount)
			}
		}
	}
	r.lightExtras.on = true
	if r.dryOpaque() {
		t.Fatal("dry variant superseded light extras")
	}
	r.lightExtras.on, r.rates.drawing = false, true
	if r.dryOpaque() {
		t.Fatal("dry variant selected during variable rate shading")
	}
}

func TestDrySurfaceMixedBatches(t *testing.T) {
	r, d := newRenderer(t, null.Config{}, Config{})
	defer closeAll(t, r, d)
	r.drySurfaces = true
	id, err := r.CreateMaterial(&gfx.MaterialDesc{Alpha: gfx.AlphaMask})
	if err != nil {
		t.Fatal(err)
	}
	r.batches = []batch{{}, {material: id}}
	if r.dryOpaque() {
		t.Fatal("cutout must keep the entire pass on the general program")
	}
	r.batches[1].shadowOnly = true
	if !r.dryOpaque() {
		t.Fatal("a shadow-only cutout disabled dry shading")
	}
	r.batches[1].shadowOnly = false
	r.mustMaterial(id).lit.Features = litBasic | LitNormalMap
	if r.dryOpaque() {
		t.Fatal("mixed normal maps must keep the general program")
	}
}

func TestDrySurfacePendingWinding(t *testing.T) {
	r, d := newRenderer(t, null.Config{}, Config{AntiAliasing: AAMSAA4x})
	defer closeAll(t, r, d)
	r.drySurfaces = true
	id, err := r.CreateMesh(cube())
	if err != nil {
		t.Fatal(err)
	}
	key := r.sceneKey(r.defMat.lit, true)
	key.Lighting = dryLighting
	if err := r.cache.Prewarm(key); err != nil {
		t.Fatal(err)
	}
	r.batches = []batch{{mesh: id}, {mesh: id, mirrored: true}}
	if r.dryOpaque() || !r.incomplete {
		t.Fatal("pending mirrored draw must keep both draws on the general program")
	}
	if _, state := r.cache.state(mirrorKey(key)); state == pipeMissing {
		t.Fatal("mirrored variant not requested")
	}
	if err := r.cache.Prewarm(mirrorKey(key)); err != nil {
		t.Fatal(err)
	}
	r.incomplete = false
	if !r.dryOpaque() || r.incomplete {
		t.Fatal("both draws must switch together once both pipelines are ready")
	}
}

func TestDrySurfaceMaterialPrewarm(t *testing.T) {
	for _, aa := range []AntiAliasing{AAOff, AAMSAA4x} {
		t.Run(string(aa), func(t *testing.T) {
			r, d := newRenderer(t, null.Config{Features: gfx.FeatureBindlessTextures}, Config{AntiAliasing: aa, MaterialTextures: 64})
			defer closeAll(t, r, d)
			r.drySurfaces, r.extras.rigid = true, true
			for _, double := range []bool{false, true} {
				desc := defaultMaterialDesc()
				desc.DoubleSided = double
				id, err := r.CreateMaterial(&desc)
				if err != nil {
					t.Fatal(err)
				}
				m := r.mustMaterial(id)
				if m.table == 0 {
					t.Fatal("expected material in the table")
				}
				if err := r.PrewarmMaterials(); err != nil {
					t.Fatal(err)
				}
				k := r.sceneKey(m.lit, true)
				k.Lighting = dryLighting
				for _, key := range []gfx.PipelineKey{k, mirrorKey(k), tableKey(k), mirrorKey(tableKey(k))} {
					for layout := range 2 {
						key.VertexLayout = uint8(layout)
						if _, ok := r.cache.peek(key); !ok {
							t.Errorf("unprepared dry pipeline %+v", key)
						}
					}
				}
			}
		})
	}
}

func TestDryOpaqueAlternatingWinding(t *testing.T) {
	r, d := newRenderer(t, null.Config{}, Config{AntiAliasing: AAOff})
	defer closeAll(t, r, d)
	r.drySurfaces = true
	id, err := r.CreateMesh(cube())
	if err != nil {
		t.Fatal(err)
	}
	k := r.defMat.lit
	k.Lighting = dryLighting
	if err = r.cache.Prewarm(k, mirrorKey(k)); err != nil {
		t.Fatal(err)
	}
	for i := range 1000 {
		r.batches = append(r.batches, batch{mesh: id, mirrored: i%2 == 1})
	}
	before := r.cache.Stats().Hits
	if !r.dryOpaque() {
		t.Fatal("dry path unexpectedly disabled")
	}
	n := r.cache.Stats().Hits - before
	if n > 2 {
		t.Errorf("two ready keys, 1000 alternating batches: %d cache hits during preflight", n)
	}
}
