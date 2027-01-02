//go:build !(windows || (android && arm64) || (((linux && !android) || darwin) && (amd64 || arm64)))

package main

import "github.com/trogonengine/trogon/foundation/core/contracts/audio"

// speakers is nil where the mixer has no device, as in a browser.
func speakers() audio.Device { return nil }
