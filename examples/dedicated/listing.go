package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/network/netcode/server"
	"github.com/trogonengine/trogon/network/netcode/services/directory"
)

type listingFlags struct {
	listen, name, region, advertise string
}

func (f *listingFlags) bind(flags *flag.FlagSet) {
	flags.StringVar(&f.listen, "directory", "", "serve the read-only HTTP game directory on this TCP address")
	flags.StringVar(&f.name, "name", "Tally", "game name to list with -directory")
	flags.StringVar(&f.region, "region", "", "region to list with -directory")
	flags.StringVar(&f.advertise, "advertise", "", "UDP IP:port for players with -directory, port 0 uses the bound port")
}

func (f listingFlags) serve(ctx context.Context, cfg server.Config, out io.Writer) error {
	if f.listen == "" {
		if f.advertise != "" || f.region != "" || f.name != "Tally" {
			return errors.New("-advertise, -name and -region require -directory")
		}
		return server.Run(ctx, cfg)
	}
	var advertised netip.AddrPort
	if f.advertise != "" {
		addr, err := netip.ParseAddrPort(f.advertise)
		if err != nil {
			return fmt.Errorf("-advertise: %w", err)
		}
		advertised = addr
	}
	games, err := directory.New(1)
	if err != nil {
		return err
	}
	ln, err := new(net.ListenConfig).Listen(ctx, "tcp", f.listen)
	if err != nil {
		return fmt.Errorf("-directory: %w", err)
	}
	cfg.Listing = &server.Listing{Directory: games, Name: f.name, Region: f.region, Advertise: advertised}
	ready := cfg.Ready
	cfg.Ready = func(addr netip.AddrPort) {
		if ready != nil {
			ready(addr)
		}
		fmt.Fprintln(out, "directory", "http://"+ln.Addr().String())
	}

	// The HTTP listener and the game share one lifetime. Stop both if
	// either fails, and wait for the game to finish saving before returning.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	web := &http.Server{
		Handler: games, ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second,
	}
	tasks := core.NewTaskGroup(ctx, "dedicated", nil)
	start := func(name string, run func() error) <-chan error {
		done := make(chan error, 1)
		if err := tasks.Go(name, func(context.Context) error {
			defer close(done) // a panic must not leave the loop below waiting
			done <- run()
			return nil
		}); err != nil {
			done <- err
		}
		return done
	}
	webDone := start("directory", func() error {
		if err := web.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	})
	gameDone := start("game", func() error { return server.Run(ctx, cfg) })
	last := time.Now()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case now := <-ticker.C:
			games.Advance(now.Sub(last))
			last = now
		case err := <-webDone:
			cancel()
			return errors.Join(err, web.Close(), <-gameDone, tasks.Shutdown(0))
		case err := <-gameDone:
			return errors.Join(err, web.Close(), <-webDone, tasks.Shutdown(0))
		}
	}
}
