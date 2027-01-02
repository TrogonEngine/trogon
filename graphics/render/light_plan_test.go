package render

import (
	"bytes"
	"math"
	"reflect"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestChangedLightBits(t *testing.T) {
	a := make([]gfx.Light, 257)
	a[5].Intensity = math.Float32frombits(0x7fc00001)
	b := slices.Clone(a)
	if changedLight(nil, nil) != -1 || changedLight(a, b) != -1 {
		t.Fatal("identical light bits should hit")
	}
	b[256].Color[1] = math.Float32frombits(1 << 31)
	if changedLight(a, b) != 256 {
		t.Fatal("missed signed zero in last light")
	}
	b[5].Intensity = math.Float32frombits(0x7fc00002)
	if changedLight(a, b) != 5 {
		t.Fatal("missed first changed NaN payload")
	}
}

// Every lane, including negative zero, must distinguish two inputs. Fail on a
// new field until the cache key accounts for it.
func TestLightPlanKey(t *testing.T) {
	var a, b gfx.Light
	if !identicalLight(&a, &b) {
		t.Fatal("empty record")
	}
	r := reflect.ValueOf(&b).Elem()
	var change func(reflect.Value)
	change = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.Array:
			for i := 0; i < v.Len(); i++ {
				change(v.Index(i))
			}
			return
		case reflect.Bool:
			v.SetBool(true)
		case reflect.Uint8, reflect.Uint32:
			v.SetUint(1)
		case reflect.Float32:
			v.SetFloat(math.Copysign(0, -1))
		default:
			t.Fatal(v.Type())
		}
		if identicalLight(&a, &b) {
			t.Fatalf("missed input %+v", b)
		}
		v.SetZero()
	}
	for i := 0; i < r.NumField(); i++ {
		change(r.Field(i))
	}
}

func TestLightPlanEquivalence(t *testing.T) {
	p := clusterPacketForBudget(256)
	v := &p.Views[0]
	var fast, slow Renderer
	var a, b viewTargets
	for _, tgt := range []*viewTargets{&a, &b} {
		tgt.lb.words = clusterWords(256)
	}
	cfg := Config{LocalLights: 128, PixelLights: 16}
	fast.opts.noShadows, slow.opts.noShadows = true, true
	pick := func(r *Renderer, slot *viewTargets) int {
		r.cfg = cfg
		r.frame.CameraPos = v.View.Inv().Col(3)
		r.stats.Lights = gfx.LightStats{}
		n, _ := r.prepareLights(p, v, slot, [MaxVolumetricLights]int{})
		return n
	}
	for i := 0; i < 120; i++ {
		switch i {
		case 5:
			p.Lights[11].Intensity = 30
		case 10:
			p.Lights[11].Position[2] = 25
		case 16:
			p.Lights[7].Color[1] = .025
		case 20:
			v.View = mgl32.Translate3D(.17, .2, .1)
		case 25:
			v.Proj = mgl32.Perspective(1, 1.4, .05, 500)
		case 30:
			p.Lights = p.Lights[:85]
		case 34:
			p.Lights = p.Lights[:256]
		case 38:
			cfg.PixelLights = 0
		case 42:
			cfg.LocalLights = 64
		case 47:
			cfg.PixelLights = 5
		case 52:
			p.Lights[2].Shadows = true
		case 57:
			p.Lights[2].Shadows = false
		case 63:
			a.rtOn, b.rtOn = true, true
		case 68:
			a.rtOn, b.rtOn = false, false
		case 71:
			p.Lights[0], p.Lights[110] = p.Lights[110], p.Lights[0]
		case 74:
			v.Proj = mgl32.Ident4()
		case 79:
			v.Proj = gfx.PerspectiveReverseZ(1, 16./9, .1)
		case 83:
			cfg.LocalLights = 256
		case 88:
			p.Lights = p.Lights[:0]
		case 92:
			p.Lights = p.Lights[:256]
		case 96:
			a.lb.reset()
		case 101:
			for j := range p.Lights {
				p.Lights[j].Intensity = 0
			}
		case 107:
			for j := range p.Lights {
				p.Lights[j].Intensity = 1
			}
		}
		b.lb.plan.valid = false
		fast.lightSel.order = nil // detect that sorting was actually skipped
		n, m := pick(&fast, &a), pick(&slow, &b)
		if i == 4 && (fast.lightSel.order != nil || n == 0 || !a.lb.plan.valid) {
			t.Fatal("missed stable selection")
		}
		if (i == 52 || i == 63 || i == 74 || i == 96) && fast.lightSel.order == nil {
			t.Fatalf("missed invalidation at %d", i)
		}
		if n != m || fast.stats.Lights != slow.stats.Lights || !slices.Equal(a.picked, b.picked) || !slices.Equal(a.favored, b.favored) ||
			a.lb.clusterData != b.lb.clusterData || !bytes.Equal(a.lb.lightData, b.lb.lightData) || !bytes.Equal(a.lb.indexData, b.lb.indexData) {
			t.Fatalf("reused selection differs at %d", i)
		}
	}
}

func TestLightPlanRadiantPlume(t *testing.T) {
	p := clusterPacketForBudget(32)
	var r Renderer
	var slot viewTargets
	r.cfg.LocalLights = 64
	slot.lb.words = clusterWords(64)
	step := func() int {
		n, _ := r.prepareLights(p, &p.Views[0], &slot, [MaxVolumetricLights]int{})
		return n
	}
	for range 4 {
		step()
	}
	normal := step()
	if normal == 0 || !slot.lb.plan.valid {
		t.Fatal("authored lights did not settle")
	}
	// These outputs belong to a single view, even on a cache hit.
	slot.waterShadows = map[int32]float32{1: 3}
	r.frame.FireSlots[0][0] = 5
	if step() != normal || len(slot.waterShadows) != 0 || r.frame.FireSlots[0][0] != 0 {
		t.Fatal("reused lights retained stale shadow or fire slots")
	}
	r.plumes.drawn = []plumeItem{{center: mgl32.Vec3{0, 0, -4}}}
	r.plumes.uniforms.Items[0].Emission = mgl32.Vec4{1, 1, 1, 1}
	r.plumes.radiant = true
	if n := step(); n != normal+1 || r.frame.FireSlots[0][0] != uint32(n) || slot.lb.plan.valid {
		t.Fatalf("fire emitted %d lights, slot %d, plan valid %v", n-normal, r.frame.FireSlots[0][0], slot.lb.plan.valid)
	}
	r.plumes.radiant = false
	r.plumes.drawn = nil
	if step() != normal || r.frame.FireSlots[0][0] != 0 {
		t.Fatal("fire light outlived its volume")
	}
}

func TestLightPlanGPUTransition(t *testing.T) {
	p := clusterPacketForBudget(128)
	v := &p.Views[0]
	var r Renderer
	var slot viewTargets
	r.cfg.LocalLights = 128
	lb := &slot.lb
	lb.words = clusterWords(128)
	step := func() { r.prepareLights(p, v, &slot, [MaxVolumetricLights]int{}) }
	for range 4 {
		step()
	}
	if !lb.plan.valid {
		t.Fatal("CPU plan did not settle")
	}
	lb.gpu = &viewClusterGPU{}
	step()
	if !lb.onGPU || !lb.dirty {
		t.Fatal("GPU transition skipped")
	}
	lb.dirty, lb.filled, lb.gpu.valid = false, lb.len(), true
	r.lightSel.order = nil
	step()
	if r.lightSel.order != nil || lb.dirty {
		t.Fatal("GPU plan missed")
	}
	lb.gpu = nil
	step()
	if lb.onGPU || !lb.pending {
		t.Fatal("CPU transition skipped")
	}
}

func TestLightPlanMovingSlot(t *testing.T) {
	p := clusterPacketForBudget(256)
	var r Renderer
	r.cfg.LocalLights = 256
	var slot viewTargets
	slot.lb.words = clusterWords(256)
	step := func() { r.prepareLights(p, &p.Views[0], &slot, [MaxVolumetricLights]int{}) }
	for range 4 {
		step()
	}
	for i := range 20 {
		p.Lights[136].Position[0] = float32(i%2) + .5
		r.lightSel.order = nil
		step()
		if !slot.lb.plan.valid || r.lightSel.order != nil {
			t.Fatalf("frame %d sorted all lights for a single move", i)
		}
	}
	step()
	r.lightSel.order = nil
	step()
	if r.lightSel.order != nil || !slot.lb.plan.valid {
		t.Fatal("did not reuse after movement stopped")
	}
}

// Force moves in both directions across word boundaries and between
// priority groups. Compare against a full selection on every step, including
// the step after each transition when the new preference bonus takes effect.
func TestLightPlanRankChanges(t *testing.T) {
	p := clusterPacketForBudget(270)
	v := &p.Views[0]
	for i := range p.Lights {
		l := &p.Lights[i]
		l.Position = mgl32.Vec3{0, 0, -6}
		l.Range = .25 + float32(i%9)/8
		l.Intensity = 1
	}
	var fast, slow Renderer
	var a, b viewTargets
	for _, r := range []*Renderer{&fast, &slow} {
		r.cfg = Config{LocalLights: 257, PixelLights: 8}
	}
	a.lb.words, b.lb.words = clusterWords(257), clusterWords(257)
	frame := 0
	step := func() bool {
		t.Helper()
		frame++
		b.lb.plan.valid = false
		fast.lightSel.order = nil
		n, _ := fast.prepareLights(p, v, &a, [MaxVolumetricLights]int{})
		m, _ := slow.prepareLights(p, v, &b, [MaxVolumetricLights]int{})
		if n != m || fast.stats.Lights != slow.stats.Lights || !slices.Equal(a.picked, b.picked) ||
			!slices.Equal(a.favored, b.favored) || a.lb.clusterData != b.lb.clusterData ||
			!bytes.Equal(a.lb.lightData, b.lb.lightData) || !bytes.Equal(a.lb.indexData, b.lb.indexData) {
			t.Fatalf("rank update differs at frame %d", frame)
		}
		return fast.lightSel.order == nil
	}
	for range 4 {
		step()
	}
	for _, i := range []int{0, 7, 9, 15, 16, 31, 32, 33, 255, 256} {
		for _, intensity := range []float32{1.05, 1} {
			p.Lights[i].Intensity = intensity
			if !step() {
				t.Fatalf("full sort for in-group edit of light %d", i)
			}
		}
	}
	// Two changes without a rank shift, followed by eight simultaneous
	// shifts whose overlapping ranges cross several mask words.
	p.Lights[17].Range, p.Lights[240].Range = 2, 3
	if !step() {
		t.Fatal("full sort for two range edits")
	}
	for _, intensity := range []float32{1.05, 1} {
		for _, i := range []int{21, 32, 47, 65, 133, 191, 220, 256} {
			p.Lights[i].Intensity = intensity
		}
		if !step() {
			t.Fatal("full sort for eight in-group edits")
		}
	}
	for _, edit := range []func(){
		func() {
			// The earlier move has already patched masks when the
			// second light enters the pixel group and forces a rebuild.
			p.Lights[38].Intensity = 1.05
			p.Lights[256].Intensity = 2
		},
		func() { p.Lights[256].Intensity = .1 }, // leaves local group
		func() { p.Lights[10].Position[2] = 6 }, // behind camera
		func() { p.Lights[12].Intensity = 0 },
		func() {
			for i := 0; i < 9; i++ {
				p.Lights[40+i].Range += 1
			}
		},
	} {
		edit()
		if step() {
			t.Fatalf("missed invalidation at frame %d", frame)
		}
		step()
		step()
	}
}
