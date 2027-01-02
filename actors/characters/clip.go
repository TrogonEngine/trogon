package characters

import (
	"fmt"
	"slices"
	"sort"
	"time"
)

// Key sets a normalized morph weight at an absolute time from clip start.
type Key struct {
	At    time.Duration `json:"at_ns"`
	Value float64       `json:"value"`
}

// Track animates one control. Keys must be nonnegative and strictly increasing.
type Track struct {
	Morph string `json:"morph"`
	Keys  []Key  `json:"keys"`
}

// Weight describes one sampled control, applied to every matching part.
type Weight struct {
	Morph string
	Value float64
}

// Clip is immutable. Concurrent readers must supply separate output buffers.
type Clip struct {
	base []Weight
	keys [][]Key
}

// Compile binds a clip to this character. Untracked controls keep preset values.
func (c *Character) Compile(tracks []Track) (*Clip, error) {
	clip := &Clip{base: make([]Weight, len(c.controls)), keys: make([][]Key, len(c.controls))}
	for i, name := range c.controls {
		clip.base[i] = Weight{Morph: name, Value: c.preset.Weights[name]}
	}
	for _, tr := range tracks {
		i, ok := slices.BinarySearch(c.controls, tr.Morph)
		if !ok {
			return nil, fmt.Errorf("unknown morph %q", tr.Morph)
		}
		if len(tr.Keys) == 0 || clip.keys[i] != nil {
			return nil, fmt.Errorf("empty or duplicate track for %q", tr.Morph)
		}
		for j, k := range tr.Keys {
			if k.At < 0 || j > 0 && k.At <= tr.Keys[j-1].At || !validWeight(k.Value) {
				return nil, fmt.Errorf("invalid key %d on morph %q", j, tr.Morph)
			}
		}
		clip.keys[i] = slices.Clone(tr.Keys)
	}
	return clip, nil
}

// Sample evaluates the clip directly at the playback cursor, in morph name
// order. It reuses dst when capacity permits. Tracks interpolate linearly and
// hold their first and last values outside the keyed interval.
func (c *Clip) Sample(at time.Duration, dst []Weight) []Weight {
	dst = append(dst[:0], c.base...)
	c.apply(at, dst)
	return dst
}

// apply overwrites only the tracked controls of a base pose.
func (c *Clip) apply(at time.Duration, dst []Weight) {
	for i, keys := range c.keys {
		if len(keys) == 0 {
			continue
		}
		j := sort.Search(len(keys), func(j int) bool { return keys[j].At >= at })
		switch {
		case j == 0:
			dst[i].Value = keys[0].Value
		case j == len(keys):
			dst[i].Value = keys[j-1].Value
		case at == keys[j].At:
			dst[i].Value = keys[j].Value
		default:
			a, b := keys[j-1], keys[j]
			t := float64(at-a.At) / float64(b.At-a.At)
			dst[i].Value = mix(a.Value, b.Value, t)
		}
	}
}
