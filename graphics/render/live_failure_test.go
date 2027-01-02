package render

import (
	"errors"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

type failOnce struct{ fail bool }

func (*failOnce) Name() string { return "game.pass" }
func (p *failOnce) Encode(ctx *gfx.PassContext) error {
	if p.fail && ctx.ViewIndex == 0 { // after the textures' views
		p.fail = false
		return errors.New("once")
	}
	return nil
}

// What a failed frame would have drawn into textures is drawn by the next.
func TestTexturesAfterFailedFrame(t *testing.T) {
	r, dev, p := mirrorRoom(t, Config{})
	pass := &failOnce{}
	if err := r.RegisterPass(gfx.PassUI, pass); err != nil {
		t.Fatal(err)
	}
	sign, err := r.CreateDynamicTexture("sign", 64, 64)
	if err != nil {
		t.Fatal(err)
	}
	screen, err := r.CreateViewTexture("screen", 64, 64)
	if err != nil {
		t.Fatal(err)
	}
	p.Views = append(p.Views, gfx.View{Target: gfx.TargetTexture, Texture: screen, Interval: 100, Proj: p.Views[0].Proj, View: p.Views[0].View})
	for range 2 {
		if err := r.Render(p); err != nil {
			t.Fatal(err)
		}
		waitPipelines(t, r)
	}
	drawn := func(label string) (n int) {
		for _, q := range dev.LastSubmit().Passes {
			if dev.Label(q.Color.Target.Resource()) == label {
				n++
			}
		}
		return n
	}
	for _, broken := range []bool{false, true} {
		if err := r.WriteDynamicTexture(sign, make([]byte, 64*64*4)); err != nil {
			t.Fatal(err)
		}
		r.live.list[screen].drawn = false
		if pass.fail = broken; broken {
			if err := r.Render(p); err == nil {
				t.Fatal("the frame did not fail")
			}
		}
		if err := r.Render(p); err != nil {
			t.Fatal(err)
		}
		if a, b := drawn("sign"), drawn("screen"); a != 6 || b != 7 {
			t.Errorf("after a failed frame %v: %d levels of the sign and %d of the screen", broken, a, b)
		}
		if err := r.Render(p); err != nil {
			t.Fatal(err)
		}
		if a, b := drawn("sign"), drawn("screen"); a != 0 || b != 0 {
			t.Errorf("the levels are drawn again: %d and %d", a, b)
		}
	}
}
