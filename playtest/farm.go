package playtest

import "time"

// SeedResult is one seed's outcome on a farm, which runs one scenario
// over many seeds in parallel (blueprint §10 sim.farm, §4.7).
type SeedResult struct {
	Seed uint64 `json:"seed"`
	Case Case   `json:"case"`
	// Crashed: the worker process running this seed died before it
	// answered. Case.Failure says so; the farm ran the other seeds.
	Crashed bool `json:"crashed,omitempty"`
}

// FarmReport is the outcome of one farm run.
type FarmReport struct {
	// Results follow the order of the requested seeds. When Truncated,
	// seeds that did not finish before the deadline are left out.
	Results []SeedResult `json:"results"`
	// Workers is the number of worker processes that ran at once.
	Workers int `json:"workers"`
	// Trials is the number of seeds run to an outcome, crashes included.
	Trials int `json:"trials"`
	// Started counts the worker processes this run started; workers
	// kept from an earlier run are not counted.
	Started int `json:"started"`
	// Restarts counts worker processes started again after a crash.
	Restarts int `json:"restarts,omitempty"`
	// Truncated: the run's wall-clock deadline passed first.
	Truncated bool          `json:"truncated,omitempty"`
	Elapsed   time.Duration `json:"-"`
}
