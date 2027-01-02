package trogon

import (
	"os"
	"strconv"

	"github.com/trogonengine/trogon/foundation/core"
)

// SystemWorkersEnv names the environment variable that sets how many
// systems a Trogon host runs at the same time, when the host is not told
// otherwise. Unset, hosts use [core.DefaultWorkers]; 1 runs every stage
// serially, in canonical order, which keeps a panicking system's own stack
// and is the setting to debug with. The simulation's results are the same
// either way.
const SystemWorkersEnv = "TROGON_SYSTEM_WORKERS"

// SystemWorkers returns the integer in [SystemWorkersEnv], or 0 when it is
// unset or not an integer.
func SystemWorkers() int {
	n, err := strconv.Atoi(os.Getenv(SystemWorkersEnv))
	if err != nil {
		return 0
	}
	return n
}

// ParallelSystems sets how many systems app runs at the same time (see
// [core.App.SetSystemWorkers]): n, or when n is 0 what [SystemWorkers]
// says, where 0 again means [core.DefaultWorkers]. Call it before Start.
func ParallelSystems(app *core.App, n int) error {
	if n == 0 {
		n = SystemWorkers()
	}
	return app.SetSystemWorkers(n)
}
