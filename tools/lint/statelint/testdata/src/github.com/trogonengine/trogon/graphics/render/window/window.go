// Package window stands in for the window plugin, whose OS handles are on
// the allowlist.
package window

var user32 = new(int) // listed in allow.txt

var other int // want `statelint: package-level variable other`

func use() { _, _ = user32, other }
