package presence_test

import (
	"fmt"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/actors/characters"
	"github.com/trogonengine/trogon/actors/characters/presence"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// A game lists its characters once and puts one in the world by the name of
// its preset. This one is headless; with scenerender in the App the same code
// draws it.
func Example() {
	part := func(id, slot string, mesh byte, morphs ...string) presence.Part {
		return presence.Part{Mesh: uuid.UUID{mesh}, Part: characters.Part{ID: id, Slot: slot, Rig: "human", BindPose: "a-pose",
			Source: "example", Rights: "example", Morphs: morphs}}
	}
	cfg := presence.DefaultConfig()
	cfg.Rigs = []presence.Rig{{Rig: characters.Rig{ID: "human", BindPose: "a-pose", Slots: []characters.Slot{{ID: "body"}, {ID: "face"}}}}}
	cfg.Parts = []presence.Part{part("coat", "body", 1), part("face", "face", 2, "blink", "smile")}
	cfg.Presets = []presence.Preset{{Rig: "human", Preset: characters.Preset{ID: "guide", Parts: []string{"coat", "face"}}}}
	cfg.Scripts = map[string]characters.Script{"greet": {Expression: []characters.Track{
		{Morph: "smile", Keys: []characters.Key{{At: 0}, {At: time.Second, Value: 1}}}}}}

	app := core.NewApp(store.NewPlugin(), presence.NewPlugin(cfg))
	if err := app.Start(); err != nil {
		panic(err)
	}
	defer app.Shutdown()
	w, err := app.CreateWorld(core.WorldConfig{Name: "play", Mode: core.WorldPlay})
	if err != nil {
		panic(err)
	}
	s, _ := world.StoreOf(w)
	id := uuid.UUID{1}
	e, err := s.Spawn(id)
	if err != nil {
		panic(err)
	}
	if _, err := s.Add(e, world.TransformComponentID); err != nil {
		panic(err)
	}
	c, err := s.Add(e, presence.CharacterComponentID)
	if err != nil {
		panic(err)
	}
	c.(*presence.Character).Preset = core.MustText("guide")
	c.(*presence.Character).Play(core.MustText("greet"))

	cast, _ := presence.Of(w)
	var face characters.Frame
	for tick := range 61 {
		app.Clock().RequestTicks(1)
		if err := app.Frame(0); err != nil {
			panic(err)
		}
		if tick%30 == 0 {
			cast.Frame(id, &face)
			fmt.Printf("%d ticks in: %v, done: %t\n", tick, face.Weights, cast.Done(id))
		}
	}
	// Output:
	// 0 ticks in: [{blink 0} {smile 0}], done: false
	// 30 ticks in: [{blink 0} {smile 0.5}], done: false
	// 60 ticks in: [{blink 0} {smile 1}], done: true
}
