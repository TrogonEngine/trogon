//go:build !moddownloads

package main

import "github.com/trogonengine/trogon/mods/manager"

const extraCommands = ""

var runModCommand = manager.Options.Command
