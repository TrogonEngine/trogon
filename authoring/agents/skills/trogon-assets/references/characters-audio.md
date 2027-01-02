# Character animation and sound

## Bind, animate and validate

Start with `actors/animation/GUIDE.md`. The package at `github.com/trogonengine/trogon/actors/animation` is named `anim`. Bind clip tracks against the actual rig and rest pose. Advance each actor's state on fixed ticks. Apply root motion once through gameplay and use clip markers for timed events. Test transitions, loop seams, interruption, seek and restore. For retargeting compare rest poses, joint mapping, foot contact and scale. See `go test -run '^ExampleGraph$' ./actors/animation`.

Use `characters.ImportGLTF` for modular parts in self-contained files. Match slot metadata, skin joints, bind pose and named morphs. Use the previous part list for reimport checks. Assemble a preset with `characters.Assemble`. Sample `actor.Perform` output at the audio cursor for expression, gaze, blink and viseme synchronization. Verify repeated samples after seeking with `go run ./examples/dialogue`. See `actors/characters/GUIDE.md` and `authoring/editor/docs/character-studio.md`.

For many actors sharing a rig, `posegraph.Compile` takes a table budget. Advance each actor once, keep their order stable and call `Playback.Apply` on the render thread before adding other palettes. Assign the resulting palette offsets to instances. Check `GPUAnimationStats` and CPU fallback for actors outside the table. See `actors/posegraph/README.md`.

## Mix and test

- Create `mixer.New(format, voiceLimit)`. Send `foundation/core/contracts/audio` commands from one producer, then render from a single audio callback. Route voices to the intended buses. For spatial audio align listener and source poses, ticks and velocities. Check `audio/audio3d/README.md` for output modes and `audio/mixer/docs/effects.md` for processing.
- For an existing clip use `go run ./cmd/assetbake scan audio/mixer/testdata/tone.ogg` as the command pattern. Use `-bus` and the project's profile for loudness checks. Keep source clipping and silence separate from runtime masking.
- Test exact playback with `audio/mixer/null`. For game events use `mixer.NewRecorder` as output, label clips and entities, call `Event` and `EndTick`, then inspect `Recording().Report`. Run `go run ./examples/platforms -listen examples/platforms/testdata/scenarios/arrivals.json`. Compare onset delay, masking, voice limits and missing events. An offline report excludes device latency. For browser sound, test after a real user gesture.
- Use `audio/mixer/GUIDE.md` and `examples/platforms/listen.go` to wire a project scenario. A host can offer `audio.listen` through `headless.Options.ListenScenario`.
