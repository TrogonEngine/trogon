package params

import "encoding/json"

type AudioListen struct {
	Name     string          `json:"name,omitempty"`
	Scenario json.RawMessage `json:"scenario,omitempty"`
	From     uint64          `json:"from,omitempty"` // ticks
	To       uint64          `json:"to,omitempty"`
	Rows     int             `json:"rows,omitempty"`
	Buckets  int             `json:"buckets,omitempty"`
}

type AudioClip struct {
	Path    string `json:"path"`
	Rows    int    `json:"rows,omitempty"`
	Buckets int    `json:"buckets,omitempty"`
}
