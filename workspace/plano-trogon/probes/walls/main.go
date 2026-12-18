// Command walls checks 3-D rigid body contact against a thin static wall.
// Run via walls.py with Studio's original pins and with the local workspace.
package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"slices"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/core"
	cp "github.com/trogonengine/core/contracts/physics"
	cw "github.com/trogonengine/core/contracts/world"
	"github.com/trogonengine/core/world"
	"github.com/trogonengine/physics"
)

const lanes = 64
const ticks = 8

type result struct {
	Shape                     string
	Thickness, Speed, Ratio   float64
	Contacts, Crossed, Missed int
	Replay                    bool
	Trace                     string
	NSPerBodyTick             int64
}

func check(err error) {
	if err != nil {
		panic(err)
	}
}

func measure(kind string, thickness, speed float64, reverse bool) (result, []byte) {
	app := core.NewApp(world.New(), physics.New())
	check(app.Start())
	defer func() { check(app.Shutdown()) }()
	app.Clock().SetPaused(true)
	w, err := app.CreateWorld(core.WorldConfig{Name: "wall", Mode: core.WorldPlay})
	check(err)
	sp, _ := cp.SpaceOf(w)
	check(sp.SetGravity(mgl32.Vec3{}))
	s, _ := cw.StoreOf(w)
	var bodies [lanes]cw.Entity
	const size = .05
	spawn := func(id byte, pos mgl32.Vec3, c cp.Collider) cw.Entity {
		e, err := s.Spawn(uuid.UUID{id})
		check(err)
		raw, err := s.Add(e, cw.TransformComponentID)
		check(err)
		raw.(*cw.Transform).Position = pos
		raw, err = s.Add(e, cp.ColliderComponentID)
		check(err)
		*raw.(*cp.Collider) = c
		return e
	}
	wall := cp.DefaultCollider()
	wall.HalfExtents = mgl32.Vec3{float32(thickness / 2), 1, lanes + 1}
	spawn(255, mgl32.Vec3{}, wall)
	c := cp.DefaultCollider()
	switch kind {
	case "sphere":
		c.Shape, c.Radius = cp.ShapeSphere, size
	case "capsule":
		c.Shape, c.Radius, c.Height = cp.ShapeCapsule, size, .3
	case "box":
		c.Shape, c.HalfExtents = cp.ShapeBox, mgl32.Vec3{size, size, size}
	default:
		panic(kind)
	}
	travel := speed / core.DefaultTickRate
	for i := range lanes {
		j := i
		if reverse {
			j = lanes - 1 - i
		}
		// Contact is expected between one and two ticks after release.
		x := -thickness/2 - size - travel*(1+(float64(j)+.5)/lanes)
		e := spawn(byte(j+1), mgl32.Vec3{float32(x), 0, float32(2*j - lanes + 1)}, c)
		bodies[j] = e
		raw, err := s.Add(e, cp.RigidBodyComponentID)
		check(err)
		raw.(*cp.RigidBody).LinearVelocity = mgl32.Vec3{float32(speed), 0, 0}
	}
	row := result{Shape: kind, Thickness: thickness, Speed: speed, Ratio: travel / thickness}
	var hit, crossed [lanes]bool
	var trace []byte
	var elapsed time.Duration
	for k := range ticks {
		app.Clock().RequestTicks(1)
		start := time.Now()
		check(app.Frame(time.Millisecond))
		elapsed += time.Since(start)
		if len(sp.Refused()) != 0 || w.Tick() != uint64(k+1) {
			panic("refused body or missing tick")
		}
		for _, h := range sp.Contacts() {
			j := int(h.Body[0]) - 1
			if j < 0 || j >= lanes || h.Other != (uuid.UUID{255}) {
				panic("unexpected contact pair")
			}
			trace = append(trace, byte(k), byte(j), byte(h.Phase))
			if h.Phase == cp.TriggerEnter {
				hit[j] = true
				row.Contacts++
			}
		}
		for j, e := range bodies {
			x := s.Get(e, cw.TransformComponentID).(*cw.Transform).Position[0]
			if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) {
				panic("invalid body position")
			}
			if x > 0 {
				crossed[j] = true
			}
		}
	}
	for j := range lanes {
		if crossed[j] {
			row.Crossed++
		}
		if !hit[j] {
			row.Missed++
		}
	}
	row.Trace = fmt.Sprintf("%x", sha256.Sum256(trace))
	row.NSPerBodyTick = elapsed.Nanoseconds() / (lanes * ticks)
	return row, trace
}

func main() {
	var rows []result
	ok := true
	for _, kind := range []string{"sphere", "capsule", "box"} {
		for _, speed := range []float64{1, 2, 4, 8, 16, 32, 64, 100, 200, 400, 600, 800, 1000} {
			for _, thickness := range []float64{.001, .01, .1} {
				r, a := measure(kind, thickness, speed, false)
				other, b := measure(kind, thickness, speed, true)
				r.Replay = slices.Equal(a, b) && r.Crossed == other.Crossed && r.Missed == other.Missed
				r.NSPerBodyTick = (r.NSPerBodyTick + other.NSPerBodyTick) / 2
				if !r.Replay || r.Crossed > 0 || r.Missed > 0 {
					ok = false
				}
				rows = append(rows, r)
			}
		}
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	check(enc.Encode(struct {
		Lanes, Ticks, Hz int
		Results          []result
	}{lanes, ticks, core.DefaultTickRate, rows}))
	if !ok {
		os.Exit(1)
	}
}
