package agent_test

import (
	"encoding/json"
	"fmt"

	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

// A request for the lamps within a room, with their transforms.
func ExampleEntityFindParams() {
	b, _ := json.Marshal(agent.EntityFindParams{
		World:      "edit:rooms/hall.scene",
		Name:       "lamp",
		With:       []string{"gfx.light"},
		Bounds:     &agent.Bounds{Min: [3]float32{-4, 0, -3}, Max: [3]float32{4, 3, 3}},
		Components: []string{"world.transform"},
	})
	m, _ := agent.Method(agent.MethodEntityFind)
	fmt.Println(m.Group(), m.Op())
	fmt.Println(string(b))
	// Output:
	// entity find
	// {"world":"edit:rooms/hall.scene","name":"lamp","with":["gfx.light"],"bounds":{"min":[-4,0,-3],"max":[4,3,3]},"components":["world.transform"]}
}
