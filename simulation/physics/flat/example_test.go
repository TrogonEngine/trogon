package flat_test

import (
	"fmt"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/simulation/physics/flat"
)

// A character jumps from the ground up through a one-way platform, lands
// on it, and drops back through it.
func Example() {
	var space flat.Space
	ground := flat.DefaultCollider()
	ground.ID = uuid.MustParse("00000000-0000-0000-0000-000000000001")
	ground.Shape = flat.Box(mgl32.Vec2{10, 0.5})
	ground.Position = mgl32.Vec2{0, -0.5}
	platform := flat.DefaultCollider()
	platform.ID = uuid.MustParse("00000000-0000-0000-0000-000000000002")
	platform.Shape = flat.Box(mgl32.Vec2{1, 0.1})
	platform.Position = mgl32.Vec2{0, 1.4}
	platform.OneWay = true
	for _, c := range []flat.Collider{ground, platform} {
		if err := space.Add(c); err != nil {
			fmt.Println(err)
			return
		}
	}

	hero := flat.DefaultCharacter()
	hero.ID = uuid.MustParse("00000000-0000-0000-0000-00000000000a")
	hero.OnFloor = true
	characters := []flat.Character{hero}
	c := &characters[0]

	const dt = float32(1) / 60
	where := "the ground"
	for tick := range 120 {
		switch tick {
		case 10:
			c.Velocity[1] = 9 // jump
		case 80:
			c.DropThrough = true
		}
		c.Velocity[1] -= 20 * dt // gravity is the game's
		wasOnFloor := c.OnFloor
		if err := space.Step(dt, characters); err != nil {
			fmt.Println(err)
			return
		}
		switch {
		case wasOnFloor && !c.OnFloor:
			fmt.Printf("leaves %s\n", where)
		case !wasOnFloor && c.OnFloor:
			where = "the ground"
			if c.Floor == platform.ID {
				where = "the platform"
			}
			fmt.Printf("lands on %s at %.1f m\n", where, c.Position[1])
		}
	}
	// Output:
	// leaves the ground
	// lands on the platform at 1.5 m
	// leaves the platform
	// lands on the ground at 0.0 m
}
