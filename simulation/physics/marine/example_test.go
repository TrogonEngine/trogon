package marine_test

import (
	"fmt"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/simulation/physics/marine"
)

func ExampleSailLoad() {
	// A 2 m² triangular sail moving with a boat at 2 m/s in a 6 m/s breeze.
	p := []mgl32.Vec3{{0, 0, 0}, {2, 0, 0}, {0, 2, 0}}
	prev := make([]mgl32.Vec3, len(p))
	for i, x := range p {
		prev[i] = x.Sub(mgl32.Vec3{0, 0, 2.0 / 120})
	}
	load := marine.SailLoad(p, prev, [][3]int{{0, 1, 2}}, mgl32.Vec3{0, 0, 6}, mgl32.Vec3{}, 1.0/120, 1)
	fmt.Printf("Thrust %.1f N, roll moment %.1f N m\n", load.Force[2], load.Torque[0])
	// Output:
	// Thrust 19.6 N, roll moment 13.1 N m
}

func ExampleRippleGrid() {
	grid, err := marine.NewRippleGrid(33, 33, -8, -8, 0, .5, 3, 1)
	if err != nil {
		panic(err)
	}
	// Move a partially submerged object, depositing its full instantaneous
	// volume on each tick. Body.Displace can submit these samples directly.
	for i := range 60 {
		grid.Displace(float32(i)/60, 0, .01)
		if err := grid.Step(1.0 / 60); err != nil {
			panic(err)
		}
	}
	h, ok := grid.HeightAt(0, 1)
	fmt.Println("Wave reached the next metre", ok && h != 0)
	// Output:
	// Wave reached the next metre true
}
