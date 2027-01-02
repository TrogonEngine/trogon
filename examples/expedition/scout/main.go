package main

import (
	"log"
	"os"

	"github.com/trogonengine/trogon/content/plugin"
	"github.com/trogonengine/trogon/content/plugin/trail"
)

// Edit this value and save to rebuild this worker during play.
const marshCost = 12

func main() {
	if err := plugin.Serve(os.Stdin, os.Stdout, trail.Navigator(marshCost)); err != nil {
		log.Fatal(err)
	}
}
