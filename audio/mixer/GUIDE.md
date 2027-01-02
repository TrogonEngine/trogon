# Get started with Trogon Mixer


Mix game audio from PCM clips and Ogg Vorbis streams, with voice limits, buses, music ducking, room occlusion, effects and reverb. [Audio3D](https://trogonengine.github.io/docs/audio3d/) places the sounds in space.

[All modules](https://trogonengine.github.io/docs/modules/) · [Changelog](https://trogonengine.github.io/docs/changelogs/mixer/)

## Install

Use Go 1.27 or later. Run this command inside your Go module.

```sh
go get github.com/trogonengine/trogon@latest
```

## Try it

From the repository root, run the [offline loop test](null/device_test.go). It checks a looping sound across partial callbacks without opening a sound device.

```sh
go test -v ./null -run '^TestOfflineLoopAcrossPartialCallbacks$'
```

## Playback

Create a mixer with `mixer.New(format, voiceLimit)`. Send it the commands of `github.com/trogonengine/trogon/foundation/core/contracts/audio` from one goroutine, and call `Render` from one audio callback.

A voice line lowers music by up to 6 dB. The mixer uses the loudest voice after distance and door attenuation. Below a gain of 0.01 the music stays at full level. At 0.25 or above the full reduction applies. The gain changes over 5 ms on attack and 200 ms on release.

Pausing fades playing sounds out over 5 ms and then holds their positions. Resuming fades them back in. If all 128 sound slots are occupied, a higher priority sound can replace a silent virtual voice with lower priority.

For deterministic playback, pass `m.Render` to `null.Device.Start` and advance the device by an exact number of frames.

For device playback, use `mixer.Output` with `gogpu.New()` from the `gogpu` subpackage. `Output.SetRate` moves a running game to another device rate. Voices, filters, compressors and limiters carry on; echoes and reverb tails in flight are lost, and on headphones the far ear drops out for under a millisecond.

`gogpu.New()` also plays in a browser (`GOOS=js GOARCH=wasm`) through Web Audio. A browser lets a page make sound only after a user gesture, so the device waits for the page's first click, key or touch and `Output` keeps the mixer running silently until then; sound starts within half a second of the gesture. If the browser suspends the stream later, call `Device.Resume` from a gesture handler. `Device.SetLatency` asks for another buffer, from 1 to 1000 ms, at the next start: the default is 100 ms on native systems and 250 ms in a browser, where a slow frame holds the only thread.

Spatial sounds follow the Doppler shift of their motion and the listener's. Give `Pose.Velocity` in metres per second, or leave it zero and the mixer derives it from the `Pose.Position` of successive `Move` and `Listener` commands and their `Tick`. A derived speed over 100 m/s counts as a jump, such as a respawn, and gives no shift; a sound whose moves stop is still again after twice their last interval, or up to a quarter of a second later if no other command with a `Tick` follows. Pitch glides to each new ratio over 30 ms. `Sound.NoDoppler` keeps a sound's pitch, and a `SetDoppler` command sets the global `Factor` (0 to 4, 0 turns it off) and the `TickRate` of the commands (60 by default).

[Bus effects and room reverb](docs/effects.md)

## Check sound without hearing it

An AI agent cannot hear, and a test should not need to. `mixer.Recorder` runs a game's sound offline, faster than real time, and reports it as numbers on the game's own ticks.

```go
rec, err := mixer.NewRecorder(mixer.New(format, 32), 60, 1) // ticks a second, first tick
// Give rec to the game as its audio.Output. For each tick:
rec.Event(audioscan.Event{Tick: tick, Name: "door_open", Entity: door}) // what should be heard
err = rec.EndTick()                                                      // after the game's tick
report, err := rec.Recording().Report(audioscan.View{})                  // ready for JSON
```

Set `Clip.Name` and `Sound.Entity` in the game's Play commands. Reports use them to name sounds and to match them to events. Playback ignores them.

- **`events`** says what became of each event. `verdict` is `heard`, `masked`, `too_quiet`, `voice_limit`, `not_in_mix`, `refused` or `no_sound`. `start_late_ticks` is the delay of the Play command. `heard_late_ms` is the delay of the first audible sample, so it includes silence at the start of a clip. `matched_by` is `clip`, `entity` or `time`. A match by time only may be chance.
- **`voices`** lists every sound with its clip, entity, position, ticks and level. `margin_db` is how far it stood over all other voices in its best band. Under -6 it counts as masked.
- **`voices_without_event`** lists sounds that no event explains. Music and ambience belong there.
- **`mix`** has the measured output: RMS, peak, LUFS, silence, samples at the limiter, onsets, four bands and a timeline.

Voices, ticks and clips come from the mixer and are exact. Masking is an estimate. It ignores direction and reverb, and a voice's own level leaves out bus effects. Onsets are rises of 6 dB or more, so quiet sounds under a loud mix have none. `tone_hz` is the strongest frequency and not always the pitch a person hears. Nothing recognises what a sound is, and delay in a real device is not included.

Two runs give the same report when the game is deterministic and its clips are in memory. Streams load in the background, so a report with streams says that runs can differ. Recording does not change the mix.

`audioscan.ScanClip` measures a single clip with the same code. The [platforms example](../../examples/platforms/README.md) shows a whole game, and [agents](../../authoring/agents/GUIDE.md#check-the-sound-of-a-game) can ask for the same report.

## Test

```sh
GOWORK=off CGO_ENABLED=0 go test ./...
```

The tests need no sound device.

[GPL v3](../../LICENSE).
