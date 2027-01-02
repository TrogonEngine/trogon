// Package params holds scenario request types shared by the engine and MCP
// bridge. The other request types live in foundation/core/contracts/agent.
package params

import "encoding/json"

type Farm struct {
	Name     string          `json:"name,omitempty"`
	Scenario json.RawMessage `json:"scenario,omitempty"`
	Seeds    []uint64        `json:"seeds"`
	Workers  int             `json:"workers,omitempty"`
	Job      bool            `json:"job,omitempty"` // run as a job (jobs.go)
}

type TestRun struct {
	Names      []string        `json:"names,omitempty"`
	Scenario   json.RawMessage `json:"scenario,omitempty"`
	Name       string          `json:"name,omitempty"`
	CheckFault bool            `json:"check_fault,omitempty"`
	World      string          `json:"world,omitempty"`
}

type TestSave struct {
	Name     string          `json:"name"`
	Scenario json.RawMessage `json:"scenario"`
	Replace  bool            `json:"replace,omitempty"`
	World    string          `json:"world,omitempty"`
}
