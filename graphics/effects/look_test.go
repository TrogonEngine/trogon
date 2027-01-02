package effects_test

import (
	"encoding/json/v2"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/effects"
)

func texturedEffect() effects.Effect {
	s := source(func(s *effects.Source) {
		s.Name = "puff"
		s.Look = effects.Look{Blend: effects.Premultiplied, Texture: "smoke.png", Atlas: [2]uint16{4, 2},
			Flipbook: effects.Flipbook{Frames: 6, Rate: 12, Loop: true, Blend: true, Random: true}, Soft: .4}
	})
	return effects.Effect{Name: "smoke", Budget: 1 << 20, Sources: []effects.Source{s}}
}

// A textured look keeps its atlas, flipbook, blend and softness through
// JSON, and reaches the packet with the texture the program names.
func TestTexturedLook(t *testing.T) {
	e := texturedEffect()
	b, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{`"blend":"premultiplied"`, `"texture":"smoke.png"`, `"atlas":[4,2]`, `"soft":0.4`, `"frames":6`, `"rate":12`, `"loop":true`} {
		if !strings.Contains(string(b), s) {
			t.Errorf("%s lacks %s", b, s)
		}
	}
	var back effects.Effect
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if back.Sources[0].Look != e.Sources[0].Look {
		t.Errorf("look %+v, want %+v", back.Sources[0].Look, e.Sources[0].Look)
	}
	if err := back.Validate(); err != nil {
		t.Fatal(err)
	}

	sys, err := effects.New(e)
	if err != nil {
		t.Fatal(err)
	}
	var asked []string
	p := &gfx.FramePacket{}
	sys.Append(p, effects.Play{Textures: func(name string) gfx.TextureID { asked = append(asked, name); return 7 }}, 1, 0)
	if len(p.Billboards) == 0 || len(p.Looks) != 1 {
		t.Fatalf("%d billboards, looks %+v", len(p.Billboards), p.Looks)
	}
	want := gfx.ParticleLook{Blend: gfx.ParticlePremultiplied, Texture: 7, Atlas: [2]uint16{4, 2}, Soft: .4,
		Flipbook: gfx.Flipbook{Frames: 6, Rate: 12, Loop: true, Blend: true, Random: true}}
	if p.Looks[0] != want || len(asked) != 1 || asked[0] != "smoke.png" {
		t.Errorf("look %+v, want %+v; asked %q", p.Looks[0], want, asked)
	}
	// Without the program's textures the look still draws, untextured.
	p = &gfx.FramePacket{}
	sys.Append(p, effects.Play{}, 1, 0)
	want.Texture = 0
	if len(p.Looks) != 1 || p.Looks[0] != want {
		t.Errorf("without textures: %+v", p.Looks)
	}
}

// Hot air reaches the packet from sources and from graphs, seen or not.
func TestHotLook(t *testing.T) {
	e := texturedEffect()
	e.Sources[0].Look = effects.Look{Blend: effects.Unseen, Heat: 1.5}
	b, err := json.Marshal(e)
	if err != nil || !strings.Contains(string(b), `"look":{"blend":"unseen","heat":1.5}`) {
		t.Fatal(string(b), err)
	}
	sys, err := effects.New(e)
	if err != nil {
		t.Fatal(err)
	}
	p := &gfx.FramePacket{}
	sys.Append(p, effects.Play{}, 1, 0)
	want := gfx.ParticleLook{Blend: gfx.ParticleUnseen, Heat: 1.5}
	if len(p.Billboards) == 0 || len(p.Looks) != 1 || p.Looks[0] != want {
		t.Errorf("%d billboards, looks %+v", len(p.Billboards), p.Looks)
	}
	g := effects.Graph{Clips: []effects.Clip{{Event: "burn", Duration: 60}},
		Emitters: []effects.Template{{Name: "air", Look: want, Source: gfx.GPUEmitter{Count: 4, Lifetime: 60}}}}
	if err := g.Validate(); err != nil {
		t.Error(err)
	}
	g.Emitters[0].Look.Heat = -1
	if g.Validate() == nil {
		t.Error("a graph with cold air")
	}
}

func TestLookValidation(t *testing.T) {
	for _, c := range []struct {
		set  func(*effects.Look)
		want string
	}{
		{func(l *effects.Look) { l.Blend = "multiply" }, "look.blend"},
		{func(l *effects.Look) { l.Atlas[0] = 300 }, "look.atlas"},
		{func(l *effects.Look) { l.Texture = "" }, "need a texture"},
		{func(l *effects.Look) { l.Soft = -1 }, "look.soft"},
		{func(l *effects.Look) { l.Heat = -1 }, "look.heat"},
		{func(l *effects.Look) { l.Flipbook.Rate = 5000 }, "look.flipbook.rate"},
	} {
		e := texturedEffect()
		c.set(&e.Sources[0].Look)
		if err := e.Validate(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.want, err)
		}
	}
	// The inspector sees the atlas and the frame count, and Set reaches them.
	e := texturedEffect()
	found := 0
	for _, f := range e.Fields() {
		switch f.Path {
		case "sources.puff.look.atlas.0", "sources.puff.look.atlas.1", "sources.puff.look.flipbook.frames", "sources.puff.look.soft", "sources.puff.look.flipbook.rate":
			found++
		}
	}
	if found != 5 {
		t.Errorf("%d of 5 look fields listed", found)
	}
	e, err := e.Set("sources.puff.look.atlas.1", 3)
	if err != nil || e.Sources[0].Look.Atlas[1] != 3 {
		t.Errorf("set atlas: %v, %v", err, e.Sources[0].Look.Atlas)
	}
}

func TestEffectQuality(t *testing.T) {
	e := texturedEffect()
	l := &e.Sources[0].Look
	for _, c := range []struct {
		resolution, lighting string
		wantResolution       gfx.ParticleResolution
		wantLighting         gfx.ParticleLighting
	}{
		{"", "", gfx.ParticleFull, gfx.ParticleAllLights},
		{"full", "ambient", gfx.ParticleFull, gfx.ParticleAmbient},
		{"half", "directional", gfx.ParticleHalf, gfx.ParticleDirectional},
		{"quarter", "adaptive", gfx.ParticleQuarter, gfx.ParticleAdaptiveLights},
		{"adaptive", "full", gfx.ParticleAdaptive, gfx.ParticleAllLights},
	} {
		l.Resolution, l.Lighting = c.resolution, c.lighting
		sys, err := effects.New(e)
		if err != nil {
			t.Fatal(err)
		}
		p := &gfx.FramePacket{}
		sys.Append(p, effects.Play{}, 1, 0)
		if len(p.Looks) != 1 || p.Looks[0].Resolution != c.wantResolution || p.Looks[0].Lighting != c.wantLighting {
			t.Errorf("resolution %q, lighting %q: got %+v", c.resolution, c.lighting, p.Looks)
		}
	}
	l.Resolution = "invalid"
	if e.Validate() == nil {
		t.Fatal("bad resolution")
	}
	l.Resolution, l.Lighting = "", "invalid"
	if e.Validate() == nil {
		t.Fatal("bad lighting")
	}
}
