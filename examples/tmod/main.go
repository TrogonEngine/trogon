// Command tmod runs a scripted lift in a play world without a window.
package main

import (
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"uuid"

	"github.com/trogonengine/trogon/content/mods/scripting"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

//go:embed lift.tmod
var lift []byte

func main() {
	if err := run(os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(out io.Writer) (err error) {
	script, err := scripting.CompileEntity(lift)
	if err != nil {
		return err
	}
	app := core.NewApp(store.NewPlugin(), scripting.NewPlugin())
	if err := app.Start(); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, app.Shutdown()) }()
	w, err := app.CreateWorld(core.WorldConfig{Name: "play:lift", Mode: core.WorldPlay})
	if err != nil {
		return err
	}
	st, _ := world.StoreOf(w)
	id := uuid.MustParse("0193a000-0000-7000-8000-0000000011f7")
	entity, err := st.Spawn(id)
	if err != nil {
		return err
	}
	if _, err = st.Add(entity, world.TransformComponentID); err != nil {
		return err
	}
	scripts := w.MustResource[*scripting.Bindings]()
	if err = scripts.Attach(id, script); err != nil {
		return err
	}

	driver := core.ManualDriver{}
	for tick := 1; tick <= 120; tick++ {
		if err = driver.Step(app); err != nil {
			return err
		}
		if err = scripts.Fault(id); err != nil {
			return err
		}
		if tick%30 == 0 {
			pose, ok := world.WorldTransform(st, entity)
			if !ok {
				return errors.New("missing lift transform")
			}
			fmt.Fprintf(out, "tick %3d   height %.2f m\n", tick, pose.Position[1])
		}
	}
	return scripts.Detach(id)
}
