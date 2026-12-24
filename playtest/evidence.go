package playtest

import "encoding/json"

// Case describes the final attempted step (one-based). Step zero means
// the scenario could not start. Hash and tick come from this simulation.
type Case struct {
	Name         string `json:"name"`
	ScenarioHash string `json:"scenario_hash,omitempty"` // SHA-256 of the validated input bytes
	Seed         uint64 `json:"seed"`
	Tick         uint64 `json:"tick"`
	Hash         string `json:"hash,omitempty"`
	Step         int    `json:"step"`
	Action       string `json:"action,omitempty"`
	Predicate    string `json:"predicate,omitempty"`
	Previous     string `json:"previous_actions,omitempty"`
	Failure      string `json:"failure,omitempty"`
}

// Evidence encodes a single measured result as a JSON object.
func (c Case) Evidence() string {
	b, _ := json.Marshal(c)
	return string(b)
}

const (
	Detected = "detected"
	Failed   = "failed"
	Skipped  = "skipped"
)

// Fault captures the first failure on a disposable route. All step numbers
// here and in Case are one-based, including the replaced input.
type Fault struct {
	Status       string `json:"status"`
	Hook         string `json:"hook,omitempty"`
	MutationStep int    `json:"mutation_step,omitempty"`
	Expected     string `json:"expected,omitempty"`
	Predicate    string `json:"predicate,omitempty"`
	Step         int    `json:"step,omitempty"`
	Tick         uint64 `json:"tick,omitempty"`
	Hash         string `json:"hash,omitempty"`
	Detail       string `json:"detail"`
}
