package main

import (
	"flag"
	"fmt"
	"os"
	"runtime"
	"runtime/debug"

	"github.com/trogonengine/village/campaign"
	"github.com/trogonengine/worlds/life"
)

func main() {
	runtime.LockOSThread()
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "village:", err)
		os.Exit(1)
	}
}

func resolveOptions(flags *flag.FlagSet, dir, profile string, all bool, opts life.Options) (life.Options, error) {
	var enabled life.Options
	if dir != "" {
		var err error
		enabled, err = campaign.Read(dir, profile)
		if err != nil {
			return life.Options{}, err
		}
	} else if profile != "" {
		return life.Options{}, fmt.Errorf("-profile requires -project")
	} else if !all {
		return opts, nil
	}
	if all {
		enabled = life.Options{Routines: true, Roaming: true, Errands: true, PersistentDrops: true}
	}
	flags.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "routines":
			enabled.Routines = opts.Routines
		case "roam":
			enabled.Roaming = opts.Roaming
		case "errands":
			enabled.Errands = opts.Errands
		case "drops":
			enabled.PersistentDrops = opts.PersistentDrops
		}
	})

	return enabled, nil
}

func run() error {
	lite := flag.Bool("agent-lite", agentOnly, "serve Pineford tools over MCP stdio without a window")
	fps := flag.Int("agent-fps", 0, "maximum on-demand map images per second (0-5, enables Agent Lite)")
	dir := flag.String("project", "", "read Pineford campaign settings from this directory")
	profile := flag.String("profile", "", "named setup in -project")
	opts := life.Options{}
	flag.BoolVar(&opts.Routines, "routines", false, "daily shifts and alarm responses")
	flag.BoolVar(&opts.Roaming, "roam", false, "roam in free time")
	flag.BoolVar(&opts.Errands, "errands", false, "villager deliveries")
	flag.BoolVar(&opts.PersistentDrops, "drops", false, "persistent lantern and hammer")
	all := flag.Bool("all", false, "enable all four optional systems")
	schedule := flag.String("schedule", "", "resident timetable and roaming settings")
	seed := flag.Uint64("seed", 12, "road network seed")
	slot := flag.String("slot", "pineford.save", "save file")
	resume := flag.Bool("resume", false, "load the slot at startup")
	screenshot := flag.String("png", "", "render a single image without a window")
	seconds := flag.Duration("duration", 0, "quit the window after this duration")
	flag.Parse()
	if *fps < 0 || *fps > 5 {
		return fmt.Errorf("-agent-fps must be in 0..5")
	}
	if *fps > 0 {
		*lite = true
	}
	var agentSlot string
	if *lite {
		flag.Visit(func(f *flag.Flag) {
			if f.Name == "slot" {
				agentSlot = *slot
			}
		})
		if *resume && agentSlot == "" {
			return fmt.Errorf("Agent Lite needs an explicit -slot to resume")
		}
		if *screenshot != "" || *seconds != 0 {
			return fmt.Errorf("window and PNG flags cannot be combined with Agent Lite")
		}
		if os.Getenv("GOMAXPROCS") == "" {
			runtime.GOMAXPROCS(min(2, runtime.GOMAXPROCS(0)))
		}
		if os.Getenv("GOMEMLIMIT") == "" {
			debug.SetMemoryLimit(96 << 20)
		}
	}
	opts, err := resolveOptions(flag.CommandLine, *dir, *profile, *all, opts)
	if err != nil {
		return err
	}
	people := cast[:]
	if *schedule != "" {
		people, err = readSchedule(*schedule)
		if err != nil {
			return err
		}
	}
	g, err := newCampaign(*seed, opts, people)
	if err != nil {
		return err
	}
	if *resume {
		if err := g.load(*slot); err != nil {
			return err
		}
	}
	if *lite {
		return serve(g, agentSlot, *fps, os.Stdin, os.Stdout)
	}
	return display(g, *slot, *screenshot, *seconds)
}
