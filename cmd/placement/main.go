// Command placement runs a trusted Go tool headlessly and prints a
// dry-run cmd.batch request. The executable runs with the caller’s permissions.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/trogonengine/trogon/authoring/editor/design/placement"
)

func run(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("placement", flag.ContinueOnError)
	dir := flags.String("project", ".", "trusted project directory (runs Go code with your permissions)")
	world := flags.String("world", "edit:main", "target world in the engine")
	inputs := flags.String("inputs", "{}", "JSON object overriding the tool's inputs")
	describe := flags.Bool("describe", false, "run the tool to print its input fields and defaults")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 1 || *world == "" {
		return fmt.Errorf("usage: placement [-project DIR] [-world WORLD] [-inputs JSON] [-describe] NAME")
	}
	values, err := placement.ParseInputs([]byte(*inputs))
	if err != nil {
		return err
	}
	p, err := placement.InProjectWithInputs(context.Background(), *dir, flags.Arg(0), values)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	if *describe {
		return enc.Encode(p.Parameters)
	}
	return enc.Encode(p.Batch(*world))
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
