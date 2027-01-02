// Command headless renders the engine's test scene offscreen, with no
// window, and writes it as a PNG.
//
//	headless -backend vulkan -out scene.png
//
// Backends: software (wgpu's CPU interpreter, works everywhere), vulkan,
// dx12, metal, gles, and null (no GPU work; the image is blank). The
// default is the platform's primary backend.
//
// Built with -tags agentapi it also hosts the simulation and the agent API
// (blueprint §10, §11): with -agent-socket and -token-file it serves the
// API on a Unix socket until SIGINT or SIGTERM instead of rendering an
// image (see package headless). A build without the tag links none of it.
//
// Built with -tags nullbackend it has the null backend only and links no
// GPU or FFI library: a fully static binary (blueprint §1, §15.16).
package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/testing/headless"
)

func main() {
	if err := headless.Run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "headless:", err)
		if errors.Is(err, gfx.ErrNoAdapter) {
			os.Exit(3)
		}
		os.Exit(1)
	}
}
