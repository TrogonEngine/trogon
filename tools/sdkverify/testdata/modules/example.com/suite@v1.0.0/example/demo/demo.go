// Package demo is a second project inside the suite module, like the
// lamps example of Playtest.
package demo

import (
	"strings"

	"example.com/suite"
)

// Scenarios runs every line of input as a scenario.
func Scenarios(input string) []string {
	return suite.Run(strings.Fields(input))
}
