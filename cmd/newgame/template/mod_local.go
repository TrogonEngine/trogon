//go:build !moddownloads

package main

import "github.com/trogonengine/mods/manager"

const extraCommands = ""

var runModCommand = manager.Options.Command
