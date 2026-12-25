package character

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"time"
)

// JointKeys returns the authored rotation keys in time order. The returned
// slice is read-only. Imported clip channels and gaze use separate tracks.
func (l Line) JointKeys(joint string) []JointKey {
	for _, tr := range l.Body {
		if tr.Joint == joint {
			return tr.Keys
		}
	}
	return nil
}

// SetJointKey inserts or replaces the local rotation at key.At.
func (e *Editor) SetJointKey(line, joint string, key JointKey) error {
	for _, angle := range []float64{key.Yaw, key.Pitch, key.Roll} {
		if math.IsNaN(angle) || math.IsInf(angle, 0) {
			return fmt.Errorf("invalid angle for %s", joint)
		}
	}
	return e.editKey("Set joint key", line, joint, nil, &key)
}

// DeleteJointKey removes one key, dropping an empty track in the same edit.
func (e *Editor) DeleteJointKey(line, joint string, at time.Duration) error {
	return e.editKey("Delete joint key", line, joint, &at, nil)
}

// MoveJointKey moves one key without overwriting a neighbouring key.
func (e *Editor) MoveJointKey(line, joint string, from, to time.Duration) error {
	return e.editKey("Move joint key", line, joint, &from, &JointKey{At: to})
}

func (e *Editor) editKey(label, line, joint string, from *time.Duration, to *JointKey) error {
	return e.Edit(label, func(p *Preset) error {
		i := slices.IndexFunc(p.Lines, func(l Line) bool { return l.ID == line })
		if i < 0 {
			return fmt.Errorf("missing line %q", line)
		}
		l := &p.Lines[i]
		if to != nil && (to.At < 0 || to.At > l.Length) {
			return fmt.Errorf("key outside line %q", line)
		}
		j := slices.IndexFunc(l.Body, func(tr JointTrack) bool { return tr.Joint == joint })
		keys := l.JointKeys(joint)
		compare := func(k JointKey, at time.Duration) int { return cmp.Compare(k.At, at) }
		if from != nil {
			index, found := slices.BinarySearchFunc(keys, *from, compare)
			if !found {
				return fmt.Errorf("no key for %s at %s", joint, *from)
			}
			if to != nil {
				t := to.At
				*to = keys[index]
				to.At = t
			}
			keys = slices.Delete(keys, index, index+1)
		}
		if to != nil {
			index, found := slices.BinarySearchFunc(keys, to.At, compare)
			if found {
				if from != nil {
					return fmt.Errorf("%s already has a key at %s", joint, to.At)
				}
				keys[index] = *to
			} else {
				keys = slices.Insert(keys, index, *to)
			}
		}
		switch {
		case j < 0:
			l.Body = append(l.Body, JointTrack{Joint: joint, Keys: keys})
		case len(keys) == 0:
			l.Body = slices.Delete(l.Body, j, j+1)
		default:
			l.Body[j].Keys = keys
		}
		return nil
	})
}
