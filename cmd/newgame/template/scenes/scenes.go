// Package scenes embeds the levels, so the game is one file.
package scenes

import _ "embed"

// Level is level.scene. Edit it in Studio.
//
//go:embed level.scene
var Level []byte
