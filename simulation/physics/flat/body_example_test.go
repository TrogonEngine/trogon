package flat_test

import (
	"fmt"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/simulation/physics/flat"
)

// A wrecking ball on a rope swings into a crate and knocks it off a ledge.
func Example_bodies() {
	id := func(n int) uuid.UUID {
		return uuid.MustParse(fmt.Sprintf("00000000-0000-0000-0000-%012d", n))
	}
	var space flat.Space
	check := func(err error) {
		if err != nil {
			panic(err)
		}
	}
	check(space.SetGravity(mgl32.Vec2{0, -9.81}))

	ground := flat.DefaultCollider()
	ground.ID, ground.Shape, ground.Position = id(1), flat.Box(mgl32.Vec2{20, 0.5}), mgl32.Vec2{0, -0.5}
	check(space.Add(ground))
	ledge := flat.DefaultCollider()
	ledge.ID, ledge.Position = id(2), mgl32.Vec2{0, 1.5}
	check(space.Add(ledge))

	crate := flat.DefaultBody() // 1 m, 100 kg
	crate.ID, crate.Position = id(3), mgl32.Vec2{0, 2.5}
	check(space.AddBody(crate))
	ball := flat.DefaultBody()
	ball.ID, ball.Shape, ball.Position = id(4), flat.Circle(0.4), mgl32.Vec2{-5, 6.5}
	ball.Mass = 300
	check(space.AddBody(ball))
	check(space.AddJoint(flat.Joint{ID: id(1), Kind: flat.Distance, A: ball.ID,
		AnchorB: mgl32.Vec2{-1, 6.5}, Limits: true, Upper: 4})) // B is the world

	landed := false
	for range 300 {
		check(space.Step(float32(1)/60, nil))
		for _, e := range space.Contacts() {
			if e.Phase != physics.TriggerEnter {
				continue
			}
			switch {
			case e.Body == crate.ID && e.Other == ball.ID:
				fmt.Printf("the ball hits with %.0f N·s\n", e.Impulse)
			case e.Other == ground.ID && e.Body == crate.ID && !landed:
				landed = true
				fmt.Println("the crate lands")
			}
		}
	}
	crate, _ = space.Body(crate.ID)
	fmt.Println("at rest:", crate.Sleeping)
	// Output:
	// the ball hits with 667 N·s
	// the crate lands
	// at rest: true
}
