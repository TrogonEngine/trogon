// Command studioext scaffolds and tests Go workspace plugins and links
// trusted plugins into a separate Studio executable.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/trogonengine/trogon/authoring/editor/studioext"
)

const usage = "use studioext new DIR MODULE, test DIR, or install OUTPUT (DIR | github.com/OWNER/REPO@VERSION)..."

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, out io.Writer) error {
	switch {
	case len(args) == 3 && args[0] == "new":
		return studioext.Scaffold(args[1], args[2])
	case len(args) == 2 && args[0] == "test":
		return studioext.Test(ctx, args[1], out)
	case len(args) >= 3 && args[0] == "install":
		var sources []studioext.Source
		for _, arg := range args[2:] {
			var src studioext.Source
			var err error
			if info, stat := os.Stat(arg); stat == nil && info.IsDir() {
				src, err = studioext.Local(arg)
			} else {
				src, err = studioext.Pinned(arg)
			}
			if err != nil {
				return err
			}
			sources = append(sources, src)
		}
		return studioext.Build(ctx, args[1], sources, out)
	}
	return errors.New(usage)
}
