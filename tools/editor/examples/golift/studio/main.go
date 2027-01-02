// Command studio opens the lift directly from Go.
package main

import (
	"context"
	"log"
	"runtime"

	"github.com/trogonengine/trogon/tools/editor/examples/golift"
	"github.com/trogonengine/trogon/tools/editor/studio"
)

func main() {
	runtime.LockOSThread()
	if err := studio.RunCode(context.Background(), golift.Scene()); err != nil {
		log.Fatal(err)
	}
}
