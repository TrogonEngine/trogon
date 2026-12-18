// Package suite stands for a runner module like Playtest (v1.0.0).
package suite

import "strings"

// Run reports one result per scenario.
func Run(scenarios []string) []string {
	out := make([]string, len(scenarios))
	for i, s := range scenarios {
		out[i] = s + " " + strings.ToUpper(s)
	}
	return out
}
