package behave_test

import (
	"fmt"
	"uuid"

	"github.com/trogonengine/trogon/simulation/ai/behave"
)

type dog struct{ hunger int }

// A dog that eats when it is hungry and naps otherwise.
func Example() {
	lib := behave.NewLibrary[*dog]()
	lib.Condition("hungry", func(t behave.Tick[*dog]) bool { return t.Game.hunger > 2 })
	lib.Action("eat", func(t behave.Tick[*dog]) behave.Status {
		if t.Game.hunger -= 2; t.Game.hunger > 0 {
			return behave.Running
		}
		return behave.Success
	})
	tree, err := behave.Spec{Root: behave.Selector(
		behave.Interrupt(behave.If("hungry"), behave.Do("eat")).Named("meal"),
		behave.Do("wait", behave.With{"ticks": 100}).Named("nap"),
	)}.Compile(lib)
	if err != nil {
		panic(err)
	}

	rex := &dog{}
	state := tree.NewState(1, uuid.UUID{1}) // the seed of the world, the ID of the agent
	for now := range uint64(5) {
		rex.hunger++
		tree.Step(now, &state, rex)
		fmt.Println(state.Last, tree.Running(&state))
	}
	// Output:
	// running [selector > nap]
	// running [selector > nap]
	// running [selector > meal > eat]
	// running [selector > nap]
	// running [selector > meal > eat]
}
