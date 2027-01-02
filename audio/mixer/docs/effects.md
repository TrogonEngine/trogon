# Bus effects and room reverb

Create a mixer with `mixer.New(format, voiceLimit)`. The examples use `audio` from `github.com/trogonengine/trogon/foundation/core/contracts/audio`.

## Configure a chain

`SetChain` replaces the effects of one bus, up to four in order: low-pass, high-pass, band-pass, peaking and shelf filters, compressor (with another bus as side chain), delay, saturator and look-ahead limiter. `SetReverb` gives one of 32 rooms its acoustics.

```go
m.Submit(audio.Command{Kind: audio.SetChain, Bus: audio.Music, Chain: audio.Chain{
	{Kind: audio.LowPass, Frequency: 600},
	{Kind: audio.Compressor, SideChain: audio.Voice, Threshold: -40, Ratio: 4, Attack: .01, Release: .3},
}})
m.Submit(audio.Command{Kind: audio.SetChain, Bus: audio.Master, Chain: audio.Chain{
	{Kind: audio.Limiter, Threshold: -1, Release: .2},
}})
m.Submit(audio.Command{Kind: audio.SetReverb, Room: 2, Reverb: audio.Cave})
```

## Signal flow

- A sound reaches the reverb through `Sound.Send`. A spatial sound uses the room of its pose, any other sound the listener's room. Doors between a room and the listener muffle its reverb as they do its sounds. Start from `SmallRoom`, `Hall`, `Cave`, `Tunnel` or `Outdoors`.
- Bus levels come before the chain. The send is taken after distance and bus level, before the chain and the ducking of music.
- Bus levels, the gain of a `Move` and the doors in front of a sound glide over 5 ms.
- Changes to effects glide over 20 ms, reverb settings over 50 ms, and reverb behind doors or in another room over 100 ms. Resending the same settings does nothing.
- `Damping` shortens the reverb at 5 kHz and spares the lows: a large room with a short `Decay` loses less at 5 kHz than it asks for.
- Values outside a documented range are clamped. A command with NaN, an infinity or an unknown kind is refused and counted by `Dropped`; `Validate` names the field.
- The limiter adds 1.5 ms of latency. Set its ceiling at -1 dBFS or lower: the mixer's last stage bends samples above 0.9, so that a mix without a limiter never passes full scale.
- `Submit` allocates the buffers of a delay, a limiter or a room the first time it is used. `Render` never allocates. At 48 kHz stereo a delay takes 0.8 MB and a room 0.4 MB.

`Sound` also takes `Speed`, `FadeIn` and `FadeOut`. `Move` changes `Speed` and `Send` along with the pose and gain, so fill them in each time. Any speed but 1 reads the clip through a cubic spline. A fading sound competes for a voice with the level it has at the moment, so a long fade out does not keep a new sound silent.

A command takes effect at the next `Render`; beyond that, the size of the callbacks changes the output only through voice stealing and the panning of moving sounds.
