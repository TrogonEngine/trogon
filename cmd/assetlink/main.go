// Command assetlink converts the files of Blender, Inkscape and other
// programs into sources that Trogon imports, and keeps them up to date while
// you work.
//
//	assetlink [flags] [folder]          convert what changed, then watch
//	assetlink -once [flags] [folder]    convert what changed and stop
//	assetlink -install-blender          install the add-on in Blender
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/content/assets/link"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stderr); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "assetlink:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stderr io.Writer) (err error) {
	f := flag.NewFlagSet("assetlink", flag.ContinueOnError)
	f.SetOutput(stderr)
	to := f.String("to", "", "folder of the results (default: beside the originals)")
	once := f.Bool("once", false, "convert what changed and stop")
	force := f.Bool("force", false, "convert everything, changed or not")
	poll := f.Bool("poll", false, "look for changes on a timer, for network folders")
	tools := f.String("tools", "", "JSON file with more tools; it names programs to run")
	blender := f.String("blender", "", "Blender program (default: blender)")
	inkscape := f.String("inkscape", "", "Inkscape program (default: inkscape)")
	dpi := f.Int("svg-dpi", 96, "pixels per inch of .svg files")
	ffmpeg := f.String("ffmpeg", "", "FFmpeg program (default: ffmpeg)")
	install := f.Bool("install-blender", false, "install the add-on in Blender and stop")
	if err := f.Parse(args); err != nil {
		return err
	}
	if *install {
		return link.InstallBlenderAddon(ctx, *blender)
	}
	if f.NArg() > 1 {
		return fmt.Errorf("expected one folder, got %d", f.NArg())
	}
	cfg := link.Config{From: "assets", To: *to, Log: slog.New(slog.NewTextHandler(stderr, nil))}
	if f.NArg() == 1 {
		cfg.From = f.Arg(0)
	}
	if *tools != "" {
		if cfg.Tools, err = link.ReadTools(*tools); err != nil {
			return err
		}
	}
	cfg.Tools = append(cfg.Tools, &link.Blender{Path: *blender}, link.Inkscape(*inkscape, *dpi), link.FFmpeg(*ffmpeg))
	l, err := link.New(cfg)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, l.Close()) }()

	first := l.Sync
	if *force {
		first = l.Rebuild
	}
	if *once {
		results, err := first(ctx)
		if err != nil {
			return err
		}
		failed := 0
		for _, r := range results {
			if r.Err != nil {
				failed++
			}
		}
		if failed > 0 {
			return fmt.Errorf("%d of %d files failed", failed, len(results))
		}
		return nil
	}
	mode := assets.WatchAuto
	if *poll {
		mode = assets.WatchPoll
	}
	// Watch before the first pass, so that nothing saved during it is lost.
	w := assets.NewWatcher(cfg.From, assets.WatchConfig{Mode: mode, Log: cfg.Log}, func(ctx context.Context, paths []string) {
		_, _ = l.Changed(ctx, paths) // it logs failures
	})
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	select {
	case <-w.Ready():
	case err := <-done:
		return err
	}
	if _, err := first(ctx); err != nil && ctx.Err() == nil {
		cancel()
		return errors.Join(err, <-done)
	}
	cfg.Log.Info("link: watching", "folder", cfg.From)
	return <-done
}
