package physics

import (
	"fmt"
	"slices"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

// Compare both a cold grid and a populated one against every translation
// in stable-ID order. The narrow phase and obstacle sweep are identical.
func checkPushScan(t *testing.T, m mover, pos vec3) vec3 {
	t.Helper()
	sp := m.sp
	sp.grid.reset()
	sp.crushed = sp.crushed[:0]
	want := pos
	for i := range sp.pushes {
		want, _ = m.pushOne(want, &sp.pushes[i])
	}
	events := slices.Clone(sp.crushed)
	for _, indexed := range []bool{false, true} {
		sp.grid.reset()
		if indexed {
			sp.grid.build(sp.dyn)
		}
		sp.crushed = sp.crushed[:0]
		got := m.push(pos)
		if got != want || !slices.Equal(events, sp.crushed) {
			t.Fatalf("start %v mask %d indexed %t: got %v events %v, want %v events %v", pos, m.b.Mask, indexed, got, sp.crushed, want, events)
		}
	}
	return want
}

func TestPushMatchesScan(t *testing.T) {
	for _, n := range []int{6, 256, 2048} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			start := vec3{-11.75, 0, -12.25}
			wall := boxShape(240, add(start, vec3{1.875, 1, 3.5}), vec3{.5, 1, .1}, ident())
			sp := newSpace([]shape{wall}, nil, nil)
			platform := func(sh shape, delta vec3) {
				prev := sh
				prev.center = sub(sh.center, delta)
				if sh.isMesh {
					prev.lo, prev.hi = prev.center, prev.center
					sp.dyn = append(sp.dyn, cubeMesh(sh.id[0], sh.center, sh.half)...)
				} else {
					prev.bounds()
					sp.dyn = append(sp.dyn, sh)
				}
				sp.prior = append(sp.prior, prev)
				sp.kin = append(sp.kin, sh)
			}
			// The second pusher starts out of reach. The third turns the
			// corner, the fourth reverses X and the fifth traps us at the wall.
			half := vec3{.2, 1, .2}
			for i, p := range []struct{ offset, delta vec3 }{
				{vec3{1.375, 1, 0}, vec3{2, 0, 0}},
				{vec3{3.25, 1, 0}, vec3{2, 0, 0}},
				{vec3{3.75, 1, 1.375}, vec3{0, 0, 2}},
				{vec3{2.375, 1, 1.875}, vec3{-2, 0, 0}},
				{vec3{1.875, 1, 3.25}, vec3{0, 0, 2}},
			} {
				sh := boxShape(byte(i+1), add(start, p.offset), half, ident())
				if i == 1 {
					sh.box, sh.isMesh = false, true
					sh.lo, sh.hi = sh.center, sh.center
				}
				platform(sh, p.delta)
			}
			// Only the character is nearby. The translation's layer test
			// uses the collider at the start of the shared ID range.
			platform(boxShape(6, vec3{-30, 1, -30}, half, ident()), vec3{1.5, 0, 0})
			other := charShape(6, vec3{-15, 0, -30}, .3, 1.2)
			other.layer = 2
			otherIndex := len(sp.dyn)
			sp.dyn = append(sp.dyn, other)

			for i := 6; i < n; i++ {
				pos := vec3{float32(i%40-20) * 5.5, 1, float32(i/40+2) * 5.25}
				sh := boxShape(7, pos, half, ident())
				sh.id = uuid.UUID{7, 14: byte(i >> 8), 15: byte(i)}
				sh.layer = 1 << (i % 3)
				platform(sh, vec3{float32(i%3 - 1), 0, float32(1 - 2*(i%2))})
			}
			sp.collectPushes(true)
			if len(sp.pushes) != n {
				t.Fatalf("collected %d pushes, want %d", len(sp.pushes), n)
			}
			body := physics.DefaultCharacterBody()
			body.Mask = 1
			m := mover{sp: sp, b: &body, id: id(250)}
			checkPushScan(t, m, start)
			if len(sp.crushed) != 1 || sp.crushed[0].Pusher != id(5) || sp.crushed[0].Obstacle != wall.id {
				t.Fatalf("push chain missed wall: %v", sp.crushed)
			}
			shared := vec3{-15, 0, -30}
			if checkPushScan(t, m, shared) == shared {
				t.Fatal("shared-ID shape never pushed")
			}
			body.Mask = 2
			if checkPushScan(t, m, shared) != shared {
				t.Fatal("masked platform pushed through its character")
			}

			// A zero layer on the character must not hide the platform.
			sp.dyn[otherIndex].layer = 0
			sp.collectPushes(true)
			body.Mask = 1
			checkPushScan(t, m, start)
			checkPushScan(t, m, shared)
			m.id = id(1)
			checkPushScan(t, m, start)
			m.id = id(250)
			for i := 6; i < n; i += n/64 + 1 {
				body.Mask = 1 << (i % 3)
				checkPushScan(t, m, sub(sp.kin[i].center, vec3{0, 1, 0}))
			}
		})
	}
}
