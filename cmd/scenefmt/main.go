// Command scenefmt is the canonical JSON formatter and checker for scene
// and prefab files with the engine's component types. See package
// github.com/trogonengine/trogon/tools/scenefmt for the rules; a game
// wraps scenefmt.Main with its own types.
//
//	scenefmt [-check | -w] [-ext .scene,.prefab] path ...
package main

import (
	"io"
	"os"

	lib "github.com/trogonengine/trogon/tools/scenefmt"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int { return lib.Main(args, stdout, stderr) }
