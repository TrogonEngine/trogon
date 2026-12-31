// Command placement runs a trusted project tool headlessly and prints a
// dry-run cmd.batch request. It never modifies scene or project files.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/trogonengine/trogon/editor/placement"
)

func run(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("placement", flag.ContinueOnError)
	dir := flags.String("project", ".", "trusted project directory")
	world := flags.String("world", "edit:main", "target world in the engine")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 1 || *world == "" {
		return fmt.Errorf("usage: placement [-project DIR] [-world WORLD] NAME")
	}
	p, err := placement.InProject(context.Background(), *dir, flags.Arg(0))
	if err != nil {
		return err
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(p.Batch(*world))
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
