// Command plugin_budgets replays recorded crowd inputs against live,
// independently limited plugins sharing one host. Run via plugin_matrix.py.
package main

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/trogonengine/core"
	"github.com/trogonengine/trogon/plugin"
)

type frame struct {
	Op             uint32
	Request, Reply string
}

type sample struct {
	Budget, AddressSpace uint64
	plugin.MemoryUsage
	Calls int
}

func run() (err error) {
	var frames []frame
	if err = json.NewDecoder(os.Stdin).Decode(&frames); err != nil {
		return err
	}
	if len(frames) != 17 || frames[0].Op != 0 || frames[len(frames)-1].Op != 1 || len(os.Args) != 4 {
		return errors.New("expected 17 frames and three plugin paths")
	}
	ceilings := [...]uint64{2048, 512, 256} // MiB for Go, Rust and C++
	var children []*plugin.Process
	var services []core.Plugin
	readings := map[string]sample{}
	for i, path := range os.Args[1:] {
		name := filepath.Base(path)
		cfg := plugin.Config{ID: name, Path: path, MaxResidentBytes: uint64(128-i*32) << 20, MaxMemoryBytes: ceilings[i] << 20}
		p, err := plugin.New(cfg)
		if err != nil {
			return err
		}
		readings[name] = sample{Budget: cfg.MaxResidentBytes, AddressSpace: cfg.MaxMemoryBytes}
		children = append(children, p)
		services = append(services, p)
	}
	app := core.NewApp(services...)
	if err = app.Start(); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, app.Shutdown()) }()
	// The protocol layer supplies the hello and shutdown frames.
	for i, f := range frames[1 : len(frames)-1] {
		req, err := hex.DecodeString(f.Request)
		if err != nil {
			return err
		}
		want, err := hex.DecodeString(f.Reply)
		if err != nil {
			return err
		}
		for _, p := range children {
			got, err := p.Call(app.Context(), f.Op, req)
			if err != nil {
				return err
			}
			if !bytes.Equal(got, want) {
				return fmt.Errorf("%s call %d: %x, want %x", p.ID(), i, got, want)
			}
			s := readings[p.ID()]
			m, ok := p.Memory()
			if !ok || m.ResidentBytes == 0 || m.ResidentBytes > m.PeakResidentBytes || m.PeakResidentBytes > s.Budget || m.PeakResidentBytes < s.PeakResidentBytes {
				return fmt.Errorf("%s invalid reading %+v", p.ID(), m)
			}
			s.MemoryUsage = m
			s.Calls++
			readings[p.ID()] = s
		}
	}
	return json.NewEncoder(os.Stdout).Encode(readings)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
