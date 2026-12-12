//go:build ignore

// gen writes glbtest.Cube to a file: go generate in package glbtest
// refreshes testdata/cube.glb.
package main

import (
	"flag"
	"log"
	"os"

	"github.com/trogonengine/trogon/plugins/assets/bake/glbtest"
)

func main() {
	out := flag.String("o", "cube.glb", "output file")
	flag.Parse()
	if err := os.WriteFile(*out, glbtest.Cube(), 0o644); err != nil {
		log.Fatal(err)
	}
}
