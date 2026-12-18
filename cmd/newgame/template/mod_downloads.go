//go:build moddownloads

package main

import (
	"io"

	"github.com/trogonengine/mods/distribution"
	"github.com/trogonengine/mods/manager"
)

const extraCommands = "|keygen|sign|fetch"

func runModCommand(o manager.Options, w io.Writer, args ...string) error {
	return (distribution.Client{Options: o}).Command(w, args...)
}
