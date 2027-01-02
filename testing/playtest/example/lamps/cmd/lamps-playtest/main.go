// Command lamps-playtest runs the lamps example's scenarios against a saved
// scene and prints one JSON record per scenario. -export writes the first
// failed case as a regression bundle that -replay runs in any checkout.
//
//	lamps-playtest -scene scene.json -dir scenarios [-scenario name]
//	    [-export bundle.json [-suggestion suggestion.json] [-include-conversation]]
//	lamps-playtest -replay bundle.json
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"

	"github.com/trogonengine/trogon/testing/playtest"
	"github.com/trogonengine/trogon/testing/playtest/example/lamps"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	if err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, out, diagnostics io.Writer) error {
	flags := flag.NewFlagSet("lamps-playtest", flag.ContinueOnError)
	flags.SetOutput(diagnostics)
	scene := flags.String("scene", "scene.json", "saved scene")
	dir := flags.String("dir", "scenarios", "scenario directory")
	name := flags.String("scenario", "", "one scenario stem, or every scenario when omitted")
	export := flags.String("export", "", "write the first failed case as a regression bundle to this file")
	suggestion := flags.String("suggestion", "", "with -export: JSON file with the agent, prompt and reply that produced the scenario")
	conversation := flags.Bool("include-conversation", false, "with -export: keep the suggestion's prompt and model reply (never credentials)")
	bundle := flags.String("replay", "", "replay a regression bundle and compare its first mismatch")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	if *bundle != "" {
		if flags.NFlag() != 1 {
			return errors.New("-replay must be used on its own")
		}
		return replay(ctx, *bundle, out)
	}
	if *export == "" && (*suggestion != "" || *conversation) {
		return errors.New("-suggestion and -include-conversation need -export")
	}
	var origin *playtest.Suggestion
	if *suggestion != "" {
		var err error
		if origin, err = readSuggestion(*suggestion); err != nil {
			return err
		}
	}
	data, err := os.ReadFile(*scene)
	if err != nil {
		return errors.New("cannot read scene")
	}
	doc, err := lamps.DecodeScene(data)
	if err != nil {
		return err
	}
	// Run on the canonical encoding, as the editor does.
	if data, err = doc.Encode(); err != nil {
		return err
	}
	names := []string{*name}
	if *name == "" {
		if names, err = playtest.Files(*dir); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	enc := json.NewEncoder(out)
	failed := 0
	var first *playtest.Case
	var writeErr error
	err = lamps.Default().Suite(data).Run(ctx, *dir, names, func(c playtest.Case, _ *playtest.Fault) {
		if c.Failure != "" {
			failed++
			if first == nil {
				first = &c
			}
		}
		if writeErr = enc.Encode(c); writeErr != nil {
			cancel()
		}
	})
	if writeErr != nil {
		return writeErr
	}
	if err != nil {
		return err
	}
	if *export != "" {
		if first == nil {
			return errors.New("no failed scenario to export")
		}
		run := playtest.Run{Project: project, Case: *first, Path: filepath.Join(*dir, first.Name+".json"),
			Inputs:     []playtest.File{{Name: "scene", Path: *scene, Data: data}},
			Suggestion: origin,
			// The base name keeps local directories out of the bundle.
			Replay: "GOWORK=off CGO_ENABLED=0 go run ./testing/playtest/example/lamps/cmd/lamps-playtest -replay " + filepath.Base(*export)}
		if err := writeBundle(*export, run, playtest.ExportOptions{Conversation: *conversation}); err != nil {
			return err
		}
		fmt.Fprintf(diagnostics, "first failure written to %s\n", *export)
	}
	if failed > 0 {
		return fmt.Errorf("failed scenarios: %d of %d", failed, len(names))
	}
	return nil
}

// project names the lamps example in its bundles.
const project = "lamps"

// moduleRoot is the checkout that bundle paths are relative to.
func moduleRoot() string {
	if root, err := playtest.ModuleRoot("."); err == nil {
		return root
	}
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	return "."
}

func readSuggestion(path string) (*playtest.Suggestion, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.New("cannot read suggestion")
	}
	var s *playtest.Suggestion
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if dec.Decode(&s) != nil || s == nil || dec.Decode(new(json.RawMessage)) != io.EOF {
		return nil, errors.New("invalid suggestion: want {\"agent\", \"prompt\", \"reply\"}")
	}
	return s, nil
}

func writeBundle(path string, run playtest.Run, opts playtest.ExportOptions) error {
	var err error
	if run.Scenario, err = os.ReadFile(run.Path); err != nil {
		return errors.New("cannot read the failed scenario")
	}
	run.Root = moduleRoot()
	data, err := playtest.Export(run, opts)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// replay runs a bundle against this checkout's code and prints the
// comparison. It fails unless the same first mismatch reproduces.
func replay(ctx context.Context, path string, out io.Writer) error {
	f, err := os.Open(path)
	if err != nil {
		return errors.New("cannot open bundle")
	}
	data, err := io.ReadAll(io.LimitReader(f, playtest.MaxBundleBytes+1))
	f.Close()
	if err != nil {
		return errors.New("cannot read bundle")
	}
	b, err := playtest.OpenBundle(data, project)
	if err != nil {
		return err
	}
	scene, err := b.Input("scene")
	if err != nil {
		return err
	}
	r, err := playtest.Replay(ctx, b, lamps.Default().Suite(scene), moduleRoot())
	if err != nil {
		return err
	}
	if err := json.NewEncoder(out).Encode(r); err != nil {
		return err
	}
	if !r.Reproduced {
		return fmt.Errorf("replay differs from the bundle in %d fields", len(r.Differences))
	}
	return nil
}
