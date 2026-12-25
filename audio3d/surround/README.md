# Speaker rendering

Create one panner per voice with `surround.New(surround.Surround714)`. Call `Mix` with mono input, a matching interleaved buffer and a listener-relative cue. Call `Reset` before reuse.

| Preset | Interleaved channels | Bed azimuths in degrees |
|---|---|---|
| Quad | FL FR BL BR | ±45, ±135 |
| Surround51 | FL FR FC LFE SL SR | ±30, 0, ±110 |
| Surround71 | FL FR FC LFE BL BR SL SR | ±30, 0, ±150, ±90 |
| Surround714 | 7.1 followed by TFL TFR TBL TBR | 7.1 plus four heights at ±45 and ±135 |

Check `Channel` against the [device channel mask](https://learn.microsoft.com/en-us/windows-hardware/drivers/audio/channel-mask) and remap as needed. The host handles bass management, LFE routing and encoding.

Panning uses equal power at steady directions. The height layer sits at 45°. Negative elevation stays on the bed. Flat layouts ignore elevation.
