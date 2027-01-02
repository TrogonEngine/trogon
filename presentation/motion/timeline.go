package motion

import (
	"cmp"
	"errors"
	"slices"
)

// Ease controls the interval beginning at a key. The zero value is linear.
type Ease string

const (
	Linear  Ease = ""
	Smooth  Ease = "smooth"
	EaseIn  Ease = "in"
	EaseOut Ease = "out"
	Hold    Ease = "hold"
)

func (e Ease) valid() bool {
	switch e {
	case Linear, Smooth, EaseIn, EaseOut, Hold:
		return true
	}
	return false
}

func (e Ease) mix(t float64) float64 {
	switch e {
	case Smooth:
		return t * t * (3 - 2*t)
	case EaseIn:
		return t * t
	case EaseOut:
		return t * (2 - t)
	case Hold:
		return 0
	default:
		return t
	}
}

// Clone separates the editable slices, including paths and keys.
func (l Layer) Clone() Layer {
	l.Path = slices.Clone(l.Path)
	l.Keys = slices.Clone(l.Keys)
	return l
}

func (d Document) Clone() Document {
	d.Events = slices.Clone(d.Events)
	d.Layers = slices.Clone(d.Layers)
	for i, l := range d.Layers {
		d.Layers[i] = l.Clone()
	}
	return d
}

func (l Layer) find(frame int) (int, bool) {
	return slices.BinarySearchFunc(l.Keys, frame, func(k Key, f int) int { return cmp.Compare(k.Frame, f) })
}

// At interpolates at frame and holds the endpoint transforms outside the
// authored interval. Inserting that value inherits the active easing mode.
func (l Layer) At(frame int) Key {
	if len(l.Keys) == 0 {
		return Key{Frame: frame, Scale: 1, Opacity: 1}
	}
	i, exact := l.find(frame)
	if exact {
		return l.Keys[i]
	}
	if i == 0 || i == len(l.Keys) {
		k := l.Keys[min(i, len(l.Keys)-1)]
		k.Frame = frame
		return k
	}
	a, b := l.Keys[i-1], l.Keys[i]
	t := a.Ease.mix(float64(frame-a.Frame) / float64(b.Frame-a.Frame))
	blend := func(v, w float64) float64 { return v + (w-v)*t }
	return Key{Frame: frame, X: blend(a.X, b.X), Y: blend(a.Y, b.Y), Rotation: blend(a.Rotation, b.Rotation),
		Opacity: blend(a.Opacity, b.Opacity), Scale: blend(a.Scale, b.Scale), Ease: a.Ease}
}

// Adjacent returns the nearest preceding or following key, wrapping at the ends.
func (l Layer) Adjacent(frame int, next bool) int {
	if len(l.Keys) == 0 {
		return frame
	}
	i, exact := l.find(frame)
	if !next {
		i--
	} else if exact {
		i++
	}
	return l.Keys[(i+len(l.Keys))%len(l.Keys)].Frame
}

func (l *Layer) Delete(frame int) error {
	i, ok := l.find(frame)
	if !ok {
		return errors.New("select a key first")
	}
	if len(l.Keys) == 1 {
		return errors.New("a layer needs at least one key")
	}
	l.Keys = slices.Delete(l.Keys, i, i+1)
	return nil
}

// Move refuses to overwrite a different key.
func (l *Layer) Move(from, to, frames int) error {
	i, ok := l.find(from)
	if !ok {
		return errors.New("select a key first")
	}
	if to < 0 || to >= frames {
		return errors.New("outside the timeline")
	}
	if to == from {
		return nil
	}
	if _, taken := l.find(to); taken {
		return errors.New("a key already exists on that frame")
	}
	key := l.Keys[i]
	key.Frame = to
	l.Keys = slices.Delete(l.Keys, i, i+1)
	l.Set(key)
	return nil
}
