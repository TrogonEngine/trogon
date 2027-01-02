package map2d

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

func TestApplyGravity(t *testing.T) {
	for _, c := range []struct{ speed, gravity, seconds, want float32 }{
		{1.0 / 3, 20, TickSeconds, 0}, // Fused subtraction leaves a small negative speed.
		{2, 15, 1.0 / 30, 1.5},
		{-9, 30, 0.1, -10},
	} {
		m := Movement{Gravity: c.gravity, MaxFall: 10}
		if got := m.ApplyGravity(c.speed, c.seconds); math.Float32bits(got) != math.Float32bits(c.want) {
			t.Errorf("speed %v, gravity %v, step %v: got %.10g, want %.10g", c.speed, c.gravity, c.seconds, got, c.want)
		}
	}
}

func addProfile(t *testing.T, st world.Store, m Movement) {
	t.Helper()
	for i := range st.Len() {
		e := st.At(i)
		if !st.Has(e, physics.CharacterBodyComponentID) {
			continue
		}
		p, err := st.Add(e, MovementComponentID)
		if err != nil {
			t.Fatal(err)
		}
		*p.(*Movement) = m
		return
	}
	t.Fatal("missing player")
}

func TestMovementProfile(t *testing.T) {
	route := Route{{1, 0}, {1, Jump}, {118, 0}}
	type sample struct {
		Result
		peak float32
		air  int
	}
	simulate := func(profile Movement, live bool) sample {
		st := build(t, player, floor)
		if profile != DefaultMovement() {
			addProfile(t, st, profile)
		}
		r := NewRun(route)
		var got sample
		for tick := uint64(1); tick <= route.Len(); tick++ {
			var err error
			if live {
				err = r.StepInput(st, tick, route.At(tick))
			} else {
				err = r.Step(st, tick)
			}
			if err != nil {
				t.Fatal(err)
			}
			st.Propagate()
			got.peak = max(got.peak, r.Result().Y)
			if !r.player[0].OnFloor {
				got.air++
			}
		}
		got.Result = r.Result()
		if live {
			got.Done = true
		}
		if got.Profile != profile || !strings.Contains(got.String(), fmt.Sprintf("jump %g m/s", profile.JumpSpeed)) {
			t.Fatal(got.Result)
		}
		return got
	}
	test := func(profile Movement) sample {
		script, live := simulate(profile, false), simulate(profile, true)
		if script != live {
			t.Fatal("recorded and scripted runs differ", script, live)
		}
		t.Logf("profile %+v, peak %.6f m, airborne %d ticks, hash %x", profile, script.peak, script.air, script.Hash)
		return script
	}
	profile := DefaultMovement()
	base := test(profile)
	if fmt.Sprintf("%x", base.Hash) != "389a6e978d2e8574715491d3c1c8b2e1348ade7084f950b6e5e491df01cc569d" || base.air != 46 {
		t.Fatal("changed default", base)
	}
	profile.JumpSpeed = 10
	higher := test(profile)
	if higher.peak <= base.peak || higher.air <= base.air || higher.Hash == base.Hash {
		t.Fatal("take-off did not change jump")
	}
	profile.Gravity = 30
	if heavy := test(profile); heavy.peak >= higher.peak || heavy.air >= higher.air {
		t.Fatal("gravity")
	}
	profile.MaxFall = 2
	if slow := test(profile); slow.air <= higher.air {
		t.Fatal("fall limit")
	}
}

func TestMovementValidation(t *testing.T) {
	for _, bad := range []float32{float32(math.NaN()), float32(math.Inf(1)), float32(math.Inf(-1)), -1, 101} {
		for i := 0; i < 4; i++ {
			m := DefaultMovement()
			fields := [...]*float32{&m.Speed, &m.JumpSpeed, &m.Gravity, &m.MaxFall}
			*fields[i] = bad
			if m.Validate() == nil {
				t.Fatal("accepted invalid value", m)
			}
			st := build(t, player, floor)
			addProfile(t, st, m)
			r := NewRun(DefaultRoute)
			if r.StepInput(st, 1, Right) == nil || r.Result().Ticks != 0 {
				t.Fatal("invalid run accepted")
			}
		}
	}
}

func TestMovementPerCharacter(t *testing.T) {
	st := build(t, player, floor, player)
	st.Propagate()
	var level Map
	if err := level.read(st, SideView, nil); err != nil {
		t.Fatal(err)
	}
	e, _ := st.Lookup(level.Player)
	for i := range st.Len() {
		obj := st.At(i)
		if !st.Has(obj, physics.CharacterBodyComponentID) {
			continue
		}
		value, err := st.Add(obj, MovementComponentID)
		if err != nil {
			t.Fatal(err)
		}
		m := value.(*Movement)
		*m = DefaultMovement()
		if obj == e {
			m.Speed = 2
		} else {
			m.Speed = 7
		}
	}
	run := NewRun(Route{{30, Right}})
	for tick := uint64(1); tick <= 30; tick++ {
		if err := run.Step(st, tick); err != nil {
			t.Fatal(err)
		}
		st.Propagate()
	}
	if got := run.Result(); got.Profile.Speed != 2 || abs(got.X-1) > .001 {
		t.Fatal(got)
	}
}
