package agent

// The farm (blueprint §10 "Farm and diagnostics", §4.7, M5.5).
const MethodSimFarm = "sim.farm"

// farmMethods are listed by [Methods].
func farmMethods() []MethodInfo {
	return []MethodInfo{
		{MethodSimFarm, AccessRead, false, "Run one scenario (saved name or inline) over many seeds in parallel worker processes; per-seed cases in seed order. At most max_farm_seeds; each seed is charged its ticks. With job: true it answers at once with a job to poll (job.status)."},
	}
}
