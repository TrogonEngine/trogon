package gfx_test

import (
	"reflect"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestLimitFieldsCoverStruct(t *testing.T) {
	typ := reflect.TypeFor[gfx.Limits]()
	fields := gfx.LimitFields()
	if len(fields) != typ.NumField() {
		t.Fatalf("LimitFields has %d entries, Limits has %d fields", len(fields), typ.NumField())
	}
	for i, f := range fields {
		if f.Name != typ.Field(i).Name {
			t.Errorf("entry %d is %s, field %d is %s", i, f.Name, i, typ.Field(i).Name)
		}
		// The pointer must address the named field.
		var l gfx.Limits
		*f.Ptr(&l) = 7
		if got := reflect.ValueOf(l).Field(i).Uint(); got != 7 {
			t.Errorf("%s: Ptr addresses another field", f.Name)
		}
	}
}

// The Metal case from S0: the adapter reports MaxNonSamplerBindings = 0, so
// the WebGPU defaults are refused unless clamped.
func TestClampLimitsMetal(t *testing.T) {
	want := gfx.BaselineLimits()
	have := gfx.BaselineLimits()
	have.MaxNonSamplerBindings = 0
	have.MaxTextureDimension2D = 16384        // better: keep what we asked for
	have.MinUniformBufferOffsetAlignment = 64 // better: keep 256

	got, changed := gfx.ClampLimits(want, have)
	if got.MaxNonSamplerBindings != 0 {
		t.Errorf("MaxNonSamplerBindings = %d, want 0", got.MaxNonSamplerBindings)
	}
	if got.MaxTextureDimension2D != 8192 || got.MinUniformBufferOffsetAlignment != 256 {
		t.Errorf("better adapter limits must not raise the request: %+v", got)
	}
	if len(changed) != 1 || changed[0].Name != "MaxNonSamplerBindings" ||
		changed[0].Wanted != 1_000_000 || changed[0].Got != 0 {
		t.Fatalf("changed = %v", changed)
	}
	// An extension field does not count against the baseline.
	if below := gfx.BelowBaseline(got); len(below) != 0 {
		t.Errorf("BelowBaseline = %v, want none", below)
	}
}

func TestClampLimitsWorseAdapter(t *testing.T) {
	have := gfx.BaselineLimits()
	have.MaxTextureDimension2D = 4096
	have.MinStorageBufferOffsetAlignment = 512
	got, changed := gfx.ClampLimits(gfx.BaselineLimits(), have)
	if got.MaxTextureDimension2D != 4096 || got.MinStorageBufferOffsetAlignment != 512 {
		t.Fatalf("got %+v", got)
	}
	if len(changed) != 2 {
		t.Fatalf("changed = %v", changed)
	}
	below := gfx.BelowBaseline(got)
	if len(below) != 2 || below[0].Name != "MaxTextureDimension2D" || below[1].Name != "MinStorageBufferOffsetAlignment" {
		t.Fatalf("BelowBaseline = %v", below)
	}
	c := gfx.Caps{Limits: got, Clamped: changed}
	if len(c.BelowBaseline()) != 2 {
		t.Fatal("Caps.BelowBaseline disagrees")
	}
}

func TestBaselineValues(t *testing.T) {
	b := gfx.BaselineLimits()
	if b.MaxTextureDimension2D != 8192 || b.MaxBindGroups != 4 || b.MaxUniformBufferBindingSize != 65536 {
		t.Fatalf("baseline drifted from WebGPU core defaults: %+v", b)
	}
	if len(gfx.BelowBaseline(b)) != 0 {
		t.Fatal("baseline is below itself")
	}
}

func TestPerspectiveReverseZ(t *testing.T) {
	const near = 0.1
	p := gfx.PerspectiveReverseZ(mgl32.DegToRad(60), 16.0/9, near)
	depth := func(z float32) float32 { // view space: camera looks down -Z
		c := p.Mul4x1(mgl32.Vec4{0, 0, z, 1})
		return c.Z() / c.W()
	}
	if d := depth(-near); d < 0.9999 || d > 1.0001 {
		t.Errorf("depth at near plane = %v, want 1", d)
	}
	if d := depth(-1e7); d < 0 || d > 1e-6 {
		t.Errorf("depth far away = %v, want close to 0", d)
	}
	if depth(-10) <= depth(-20) {
		t.Error("nearer points must have greater depth")
	}
	ds := gfx.ReverseZDepth(true)
	if ds.Compare != gfx.CompareGreaterEqual || ds.Format != gfx.FormatDepth32Float || gfx.DepthClearReverseZ != 0 {
		t.Errorf("reverse-Z depth state = %+v", ds)
	}
}

func TestCommandListReuseAllocsNothing(t *testing.T) {
	var l gfx.CommandList
	record := func() {
		l.Reset()
		l.BeginPass(gfx.RenderPassDesc{Color: gfx.ColorAttachment{Target: 1}})
		l.SetPipeline(2)
		l.SetBindGroup(0, 3)
		l.SetVertexBuffer(0, 4, 0)
		l.SetIndexBuffer(5, gfx.IndexUint32, 0)
		for range 100 {
			l.DrawIndexed(36, 1, 0, 0, 0)
		}
		l.EndPass()
	}
	record()
	if l.Len() != 106 || l.Cmds[0].Op != gfx.OpBeginPass || l.Cmds[105].Op != gfx.OpEndPass {
		t.Fatalf("unexpected list: %d commands", l.Len())
	}
	if a := testing.AllocsPerRun(100, record); a != 0 {
		t.Errorf("re-recording allocates %v times", a)
	}
}

func TestHandleCounts(t *testing.T) {
	var c gfx.HandleCounts
	if c.Total() != 0 || c.String() != "none" {
		t.Fatal("zero counts")
	}
	c[gfx.KindBuffer] = 2
	c[gfx.KindPipeline] = 1
	if c.Total() != 3 || c.String() != "buffer=2 pipeline=1" {
		t.Fatalf("got %d %q", c.Total(), c.String())
	}
	if r := gfx.BufferID(9).Resource(); r.Kind != gfx.KindBuffer || r.ID != 9 {
		t.Fatal("BufferID.Resource")
	}
}
