package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"uuid"

	"github.com/trogonengine/trogon/audio/mixer"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/audio"
	"github.com/trogonengine/trogon/foundation/core/contracts/audio/audioscan"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"github.com/trogonengine/trogon/testing/headless"
	"github.com/trogonengine/trogon/testing/playtest"
)

// Scenario is one run of the example without a window or a sound card.
type Scenario struct {
	Ticks    int        `json:"ticks"`
	Arrivals int        `json:"arrivals,omitempty"` // fail with fewer
	Voices   int        `json:"voices,omitempty"`   // voice limit, 8 by default
	Hum      float32    `json:"hum,omitempty"`      // level of the background
	Listener [3]float32 `json:"listener"`
}

func parseScenario(r io.Reader) (Scenario, error) {
	var sc Scenario
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&sc); err != nil {
		return sc, err
	}
	if sc.Voices == 0 {
		sc.Voices = 8
	}
	if sc.Ticks < 1 || sc.Ticks > 36000 || sc.Voices < 1 || sc.Voices > mixer.MaxVoices || dec.Decode(new(json.RawMessage)) != io.EOF {
		return sc, errors.New("invalid scenario")
	}
	return sc, nil
}

// listen runs a scenario and records its sound beside its events.
func listen(ctx context.Context, name string, data []byte) (playtest.Case, *audioscan.Recording, error) {
	var rec *mixer.Recorder
	suite := playtest.Suite[Scenario]{Parse: parseScenario, Simulate: func(ctx context.Context, sc Scenario, c *playtest.Case) (err error) {
		rec, err = mixer.NewRecorder(mixer.New(audio.Format{Rate: 48000, Channels: 2}, sc.Voices), core.DefaultTickRate, 1)
		if err != nil {
			return err
		}
		return simulate(ctx, sc, rec, c)
	}}
	c, _, err := suite.RunData(ctx, name, data)
	if err != nil || rec == nil {
		return c, nil, err
	}
	return c, rec.Recording(), nil
}

func simulate(ctx context.Context, sc Scenario, rec *mixer.Recorder, c *playtest.Case) (err error) {
	clips := map[uuid.UUID]*audio.Clip{}
	clunk, chime := strike("clunk", 180, .4), strike("chime", 1320, .8)
	for _, track := range tracks() {
		if clips[track.Entity] = clunk; track.Ticks == 30 {
			clips[track.Entity] = chime
		}
	}
	stops := &Stops{}
	app := core.NewApp(store.NewPlugin(), &Platforms{Tracks: tracks()}, stops, &Sounds{Out: rec, Clips: clips}, &witness{rec: rec})
	if err := app.Start(); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, app.Shutdown()) }()
	w, err := app.CreateWorld(core.WorldConfig{Name: worldName, Mode: core.WorldPlay})
	if err != nil {
		return err
	}
	s, _ := world.StoreOf(w)
	for _, track := range tracks() {
		e, err := s.Spawn(track.Entity)
		if err != nil {
			return err
		}
		if _, err := s.Add(e, world.TransformComponentID); err != nil {
			return err
		}
	}
	rec.Submit(audio.Command{Kind: audio.Listener, Sound: audio.Sound{Pose: audio.Pose{Position: sc.Listener}}})
	if sc.Hum > 0 {
		rec.Submit(audio.Command{Kind: audio.Play, ID: 1 << 31, Sound: audio.Sound{Clip: hum(), Gain: sc.Hum, Bus: audio.Music}})
	}
	c.Step, c.Action = 1, "run"
	for range sc.Ticks {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := (core.ManualDriver{}).Step(app); err != nil {
			return err
		}
		if err := rec.EndTick(); err != nil {
			return err
		}
		c.Tick++
	}
	if n := stops.Total(); n < sc.Arrivals {
		return fmt.Errorf("%d arrivals, want %d", n, sc.Arrivals)
	}
	return nil
}

// witness tells the recorder what happened in the game. It does not look at
// what [Sounds] did about it, so a missing sound shows up.
type witness struct {
	core.BasePlugin
	rec *mixer.Recorder
}

func (*witness) ID() string                  { return "example.platforms.witness" }
func (*witness) Requires() []core.Capability { return []core.Capability{CapPlatforms} }

func (p *witness) Build(app *core.App) error {
	return app.AddSystem(core.PostUpdate, core.System{
		Name:     "example.platforms.witness",
		Consumes: core.Types(core.T[Arrived]()),
		Run: func(ctx *core.SystemCtx) {
			for _, ev := range ctx.Events[Arrived]() {
				p.rec.Event(audioscan.Event{Tick: ev.Tick, Name: "arrived", Entity: ev.Entity})
			}
		},
	})
}

// printReport writes the report of a scenario file as JSON.
func printReport(path string, out io.Writer) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	c, rec, err := listen(context.Background(), "scenario", data)
	if err != nil {
		return err
	}
	if rec == nil {
		return errors.New(c.Failure)
	}
	rep, err := rec.Report(audioscan.View{})
	if err != nil {
		return err
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	if err := enc.Encode(rep); err != nil {
		return err
	}
	if c.Failure != "" {
		return errors.New(c.Failure)
	}
	return nil
}

// host runs cmd/headless with this game's scenarios. Built with -tags agentapi
// it serves them to agents, who can then call audio.listen.
func host(args []string) error {
	return headless.Command{AddFlags: func(fs *flag.FlagSet) func(*headless.Options) (bool, error) {
		dir := fs.String("scenarios", "examples/platforms/testdata/scenarios", "directory of scenario files")
		return func(o *headless.Options) (bool, error) {
			o.ScenarioDir, o.ListenScenario, o.WorldAssets = *dir, listen, shapes.Assets()
			return false, nil
		}
	}}.Run(args)
}
