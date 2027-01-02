//go:build moddownloads

package main

import (
	"io"

	"github.com/trogonengine/trogon/content/mods/distribution"
	"github.com/trogonengine/trogon/content/mods/manager"
)

const extraCommands = "|keygen|sign|fetch"

func runModCommand(o manager.Options, w io.Writer, args ...string) error {
	return (distribution.Client{Options: o}).Command(w, args...)
}
