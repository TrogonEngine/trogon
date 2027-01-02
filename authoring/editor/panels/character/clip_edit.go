package character

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/go-gl/mathgl/mgl32"
)

// Time rounds a fractional clip tick to the nearest nanosecond. Keep the
// original Tick when editing an existing key, as rounding can lose precision.
func (k ClipKey) Time() time.Duration {
	return time.Duration(math.Round(float64(k.Tick) * float64(time.Second) / TickRate))
}

// ClipTick converts a playhead time to fractional 60 Hz clip ticks.
func ClipTick(at time.Duration) float32 {
	return float32(float64(at) * TickRate / float64(time.Second))
}

func (l Line) clipChannel(joint, path string) *ClipChannel {
	if l.Clip == nil || (path != "translation" && path != "scale" && path != "rotation") {
		return nil
	}
	for i := range l.Clip.Channels {
		ch := &l.Clip.Channels[i]
		if ch.Joint == joint && ch.Path == path {
			return ch
		}
	}
	return nil
}

// ClipKeys returns the read-only keys of an embedded motion
// channel in tick order. A missing or unsupported channel returns nil.
func (l Line) ClipKeys(joint, path string) []ClipKey {
	if ch := l.clipChannel(joint, path); ch != nil {
		return ch.Keys
	}
	return nil
}

func compareClipTick(k ClipKey, tick float32) int { return cmp.Compare(k.Tick, tick) }

// ClipValue samples the bind-relative motion at a fractional
// tick. Missing channels give the identity delta.
func (l Line) ClipValue(joint, path string, tick float32) [4]float32 {
	ch := l.clipChannel(joint, path)
	if ch == nil || len(ch.Keys) == 0 {
		if path == "rotation" {
			return [4]float32{0, 0, 0, 1}
		}
		if path == "scale" {
			return [4]float32{1, 1, 1}
		}
		return [4]float32{}
	}
	i, found := slices.BinarySearchFunc(ch.Keys, tick, compareClipTick)
	if found || i == 0 {
		return ch.Keys[i].Value
	}
	a := ch.Keys[i-1]
	if ch.Step || i == len(ch.Keys) {
		return a.Value
	}
	b := ch.Keys[i]
	t := (tick - a.Tick) / (b.Tick - a.Tick)
	if path == "rotation" {
		return xyzw(mgl32.QuatSlerp(quaternion(a.Value), quaternion(b.Value), t))
	}
	for axis := range 3 {
		a.Value[axis] += (b.Value[axis] - a.Value[axis]) * t
	}
	return a.Value
}

// SetClipKey inserts or replaces a bind-relative key on an existing
// motion channel. The clip may extend beyond the dialogue.
func (e *Editor) SetClipKey(line, joint, path string, key ClipKey) error {
	return e.editClipKey("Set clip key", line, joint, path, nil, &key)
}

// MoveClipKey retimes a key without overwriting another key.
func (e *Editor) MoveClipKey(line, joint, path string, from, to float32) error {
	return e.editClipKey("Move clip key", line, joint, path, &from, &ClipKey{Tick: to})
}

// DeleteClipKey removes a key while keeping at least one key on the channel.
func (e *Editor) DeleteClipKey(line, joint, path string, tick float32) error {
	return e.editClipKey("Delete clip key", line, joint, path, &tick, nil)
}

func (e *Editor) editClipKey(label, line, joint, path string, from *float32, to *ClipKey) error {
	return e.Edit(label, func(p *Preset) error {
		l, ok := p.Line(line)
		if !ok {
			return fmt.Errorf("missing line %q", line)
		}
		ch := l.clipChannel(joint, path)
		if ch == nil {
			return fmt.Errorf("no editable %s channel for %q on line %q", path, joint, line)
		}
		if to != nil && !(to.Tick >= 0 && to.Tick <= maxClipTicks) {
			return fmt.Errorf("clip key outside ticks 0 to %d", maxClipTicks)
		}
		if from != nil {
			i, found := slices.BinarySearchFunc(ch.Keys, *from, compareClipTick)
			if !found {
				return fmt.Errorf("no %s key for %s at tick %g", path, joint, *from)
			}
			if to != nil {
				to.Value = ch.Keys[i].Value
			} else if len(ch.Keys) == 1 {
				return fmt.Errorf("keep at least one %s key for %s", path, joint)
			}
			ch.Keys = slices.Delete(ch.Keys, i, i+1)
		}
		if to != nil {
			if from == nil && path == "rotation" {
				q := quaternion(to.Value)
				if !validVector(to.Value) || !(q.Len() > 1e-8) {
					return fmt.Errorf("invalid rotation for %s", joint)
				}
				to.Value = xyzw(q.Scale(1 / q.Len()))
			}
			i, found := slices.BinarySearchFunc(ch.Keys, to.Tick, compareClipTick)
			switch {
			case !found:
				ch.Keys = slices.Insert(ch.Keys, i, *to)
			case from != nil:
				return fmt.Errorf("%s already has a %s key at tick %g", joint, path, to.Tick)
			default:
				ch.Keys[i] = *to
			}
		}
		if path == "rotation" {
			alignRotations(ch.Keys)
		}
		return nil
	})
}
