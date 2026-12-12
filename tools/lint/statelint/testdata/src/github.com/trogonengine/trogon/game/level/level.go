// Package level is game code: the rule applies.
package level

var score int // want `statelint: package-level variable score`

func Add() { score++ }
