package main

import (
	"log"
	"os"

	"github.com/trogonengine/trogon/plugin"
	"github.com/trogonengine/trogon/plugin/trail"
)

// Edit this value and save to rebuild this worker during play.
const density = 225

func main() {
	if err := plugin.Serve(os.Stdin, os.Stdout, trail.Generator(density)); err != nil {
		log.Fatal(err)
	}
}
