package studio

import (
	"slices"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func selectedBody(t *testing.T, a author) map2d.Body {
	t.Helper()
	st := a.s.store()
	obj, ok := st.Lookup(a.s.current().id)
	if !ok {
		t.Fatal("no selected entity")
	}
	return map2d.GetBody(st, obj)
}

func TestBodyInspector(t *testing.T) {
	root := platformMap(t)
	var replay map2d.Result
	want := map2d.DefaultBody()
	t.Run("author", func(t *testing.T) {
		a := openPlatform(t, root)
		a.pick(7, 1)
		plain := sprite(a.s.current()).Color
		a.nudge("body/dynamic", 0, 1)
		want.Dynamic = true
		if got := selectedBody(t, a); got != want || !a.s.current().dynamic || sprite(a.s.current()).Color == plain {
			t.Fatal("enable", got, a.s.status)
		}
		if _, _, note, _ := a.s.current().look(true); note != "dynamic" {
			t.Fatal("missing hierarchy note", note)
		}
		if slices.ContainsFunc(a.s.buttons, func(b button) bool { return b.field == "platform/one_way" && !b.disabled }) {
			t.Fatal("dynamic body permits one-way")
		}
		a.key(platform.KeyZ, true, 1)
		if a.s.scene.Document.Dirty() || a.s.current().dynamic {
			t.Fatal("undo creation", a.s.status)
		}
		a.key(platform.KeyY, true, 1)
		a.nudge("map2d.body/mass", 1, 1)
		a.nudge("map2d.body/velocity_x", -1, 1)
		a.nudge("map2d.body/velocity_y", 1, 1)
		a.nudge("map2d.body/friction", 1, 1)
		a.nudge("map2d.body/restitution", 1, 1)
		a.nudge("map2d.body/angular_velocity", -1, 1)
		a.nudge("map2d.body/fixed_rotation", 1, 1)
		want.Mass = 10.8
		want.VelocityX, want.VelocityY = -.08, .08
		want.Friction, want.Restitution = .58, .04
		want.AngularVelocity, want.FixedRotation = -.08, true
		if got := selectedBody(t, a); got != want {
			t.Fatal("edited body", got, want, a.s.status)
		}
		a.nudge("body/dynamic", 0, 1)
		if a.s.current().dynamic || slices.ContainsFunc(a.s.rows(), func(r fieldRow) bool { return r.component == "map2d.body" }) {
			t.Fatal("initial conditions shown for static tile")
		}
		a.nudge("platform/one_way", 0, 1)
		if slices.ContainsFunc(a.s.buttons, func(b button) bool { return b.field == "body/dynamic" && !b.disabled }) {
			t.Fatal("one-way tile permits dynamics")
		}
		a.key(platform.KeyZ, true, 2)
		replay = a.play()
		a.key(platform.KeyS, true, 1)
		if a.s.scene.Document.Dirty() {
			t.Fatal("save", a.s.status)
		}
	})
	t.Run("reopen", func(t *testing.T) {
		a := openPlatform(t, root)
		a.pick(7, 1)
		if got := selectedBody(t, a); got != want {
			t.Fatal("reopen", got, want)
		}
		if got := a.play(); got != replay {
			t.Fatal("saved body replay", got, replay)
		}
		a.key(platform.KeyZ, true, 1)
		if selectedBody(t, a).FixedRotation {
			t.Fatal("undo across save")
		}
		a.key(platform.KeyY, true, 1)
		if selectedBody(t, a) != want || a.s.scene.Document.Dirty() {
			t.Fatal("redo across save")
		}
	})
}

func TestCrateExample(t *testing.T) {
	a := openMapExample(t, "push-crate.scene")
	a.pick(2.5, 3)
	crate := a.s.current()
	if crate.name != "Crate" || !crate.dynamic {
		t.Fatal(crate.name, a.s.status)
	}
	a.key(keyPlay, false, 1)
	a.s.advance(15)
	a.s.paint(a.size)
	falling, ok := a.s.route.Body(crate.id)
	if !ok || falling.Velocity[1] >= 0 || a.s.current().local[1] >= crate.local[1] {
		t.Fatal("crate did not fall", falling, a.s.status)
	}
	if slices.ContainsFunc(a.s.buttons, func(b button) bool { return b.field == "body/dynamic" || b.field == "map2d.body/mass" }) {
		t.Fatal("authored body controls during Play")
	}
	a.s.advance(45)
	landed, _ := a.s.route.Body(crate.id)
	if y := landed.Position[1]; y < .48 || y > .52 {
		t.Fatal("did not land on the floor", landed)
	}
	a.s.advance(120)
	pushed, _ := a.s.route.Body(crate.id)
	result := a.s.route.Result()
	if !result.Reached || result.X < 5.4 || pushed.Position[0] < 6 || pushed.Position[0] <= result.X {
		t.Fatal("player did not push crate past goal", result, pushed)
	}
	a.key(keyPlay, false, 1)
	if a.s.scene.Document.Dirty() || a.s.current().local != crate.local {
		t.Fatal("Play changed authored crate")
	}
	if got := a.play(); got != result {
		t.Fatal("replay", got, result)
	}
	a.nudge("body/dynamic", 0, 1)
	if got := a.play(); !got.Reached || got == result {
		t.Fatal("static crate should remain overhead", got, result)
	}
	a.key(platform.KeyZ, true, 1)
	if a.s.scene.Document.Dirty() || a.play() != result {
		t.Fatal("undo did not restore crate replay", a.s.status)
	}
}

func TestBodyColliderConstraints(t *testing.T) {
	a := openPlatform(t, platformMap(t))
	a.pick(7, 1)
	a.nudge("physics.collider/motion", 1, 1)
	if slices.ContainsFunc(a.s.buttons, func(b button) bool { return b.field == "body/dynamic" && !b.disabled }) {
		t.Fatal("kinematic tile permits dynamics")
	}
	a.key(platform.KeyZ, true, 1)
	a.nudge("body/dynamic", 0, 1)
	if slices.ContainsFunc(a.s.rows(), func(r fieldRow) bool {
		return r.component == "physics.collider" && (r.name() == "motion" || r.name() == "trigger")
	}) {
		t.Fatal("incompatible body controls exposed")
	}
	a.nudge("physics.collider/shape", 1, 2)
	version := a.s.scene.Document.Revision()
	a.nudge("physics.collider/shape", 1, 1)
	if a.s.scene.Document.Revision() != version || !a.s.current().dynamic || a.s.failed == "" {
		t.Fatal("mesh accepted on dynamic body", a.s.status)
	}
}
