// Command dialogue samples an authored performance on a synthetic character.
package main

import (
	"fmt"
	"log"
	"time"

	"github.com/trogonengine/trogon/actors/characters"
)

func main() {
	rig := characters.Rig{
		ID: "demo", BindPose: "neutral",
		Slots: []characters.Slot{{ID: "body"}, {ID: "face"}, {ID: "hair", Optional: true}},
	}
	catalog := []characters.Part{
		{ID: "body-a", Slot: "body", Rig: rig.ID, BindPose: rig.BindPose,
			Source: "synthetic/body", Rights: "example metadata only"},
		{ID: "face-a", Slot: "face", Rig: rig.ID, BindPose: rig.BindPose,
			Source: "synthetic/face", Rights: "example metadata only",
			Morphs: []string{"blink", "smile", "viseme.aa", "viseme.oh"}},
	}
	actor, err := characters.Assemble(rig, catalog, characters.Preset{
		ID: "guide", Parts: []string{"face-a", "body-a"}, Weights: map[string]float64{"smile": 0.25},
	})
	if err != nil {
		log.Fatal(err)
	}
	const ms = time.Millisecond
	perf, err := actor.Perform(characters.Script{
		Speech: characters.Speech{Blend: 30 * ms, Mouth: []string{"smile"}, Cues: []characters.Cue{
			{At: 100 * ms, Viseme: "viseme.aa", Weight: 1},
			{At: 200 * ms, Viseme: "viseme.oh", Weight: 0.8},
			{At: 300 * ms},
		}},
		Blink: characters.Blink{Morph: "blink", Starts: []time.Duration{220 * ms}, Close: 40 * ms, Open: 80 * ms},
		Gaze: characters.Gaze{
			Eyes:  characters.Angles{Yaw: 0.6, Pitch: 0.4},
			Head:  characters.Angles{Yaw: 1.2, Pitch: 0.5},
			Looks: []characters.Look{{At: 0, Target: [3]float64{0, 0, 1}}, {At: 300 * ms, Target: [3]float64{2, 0.3, 1}}},
		},
	})
	if err != nil {
		log.Fatal(err)
	}
	var frame characters.Frame
	for _, ms := range []int{0, 115, 150, 250, 350, 150} {
		perf.Sample(time.Duration(ms)*time.Millisecond, &frame)
		fmt.Printf("%3d ms", ms)
		for _, w := range frame.Weights {
			fmt.Printf("  %s=%.2f", w.Morph, w.Value)
		}
		fmt.Printf("  eyes=%+.2f/%+.2f head=%+.2f/%+.2f\n", frame.Eyes.Yaw, frame.Eyes.Pitch, frame.Head.Yaw, frame.Head.Pitch)
	}
}
