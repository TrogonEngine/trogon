package agent

// The farm (blueprint §10 "Farm and diagnostics", §4.7, M5.5).
const MethodSimFarm = "sim.farm"

// farmMethods are listed by [Methods].
func farmMethods() []MethodInfo {
	return []MethodInfo{
		{MethodSimFarm, AccessRead, false, "Run a saved or inline scenario in parallel across max_farm_seeds or fewer seeds. Results follow seed order. Each seed costs ticks. Use job for async polling."},
	}
}
