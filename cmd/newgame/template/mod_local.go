//go:build !moddownloads

package main

import "github.com/trogonengine/trogon/content/mods/manager"

const extraCommands = ""

var runModCommand = manager.Options.Command
