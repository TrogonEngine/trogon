// Package kernel is outside plugins/ and game/: not checked.
package kernel

var registry = map[string]int{}

func Get(k string) int { return registry[k] }
