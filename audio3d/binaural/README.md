# Headphone rendering

Use one renderer per mono source. Mix into stereo float32 with angles in radians and linear gain. Feed `TailFrames` of silence after playback, then call `Reset` before reuse.

- `binaural.New(48000)` approximates ear delay with the [Woodworth model](https://pmc.ncbi.nlm.nih.gov/articles/PMC3985894/) and filters the far ear. Front/back and elevation can sound identical.
- `binaural.NewMeasured(responses)` crossfades between the nearest measured directions. Supply licensed, short left/right responses at playback rate with ear timing intact. The host tracks head pose.
