package studio

import (
	"errors"
	"fmt"
	"image"
	"slices"
	"time"

	"github.com/trogonengine/trogon/actors/animation/entity"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

type clipState struct {
	clip                entity.Clip
	active, frame, slot int
	changed             bool
}

type clipDesk struct {
	variations []*clipVariation
	comparing  *clipVariation
	clipState
	e                          *studio
	s                          *sheet
	file                       project.AnimationFile
	edit                       *transformEdit
	bound                      *entity.Animation
	undo, redo                 []clipState
	start                      time.Time // last preview sample, zero while stopped
	elapsed                    time.Duration
	from                       int
	ghosts, pingPong           bool
	layer                      *image.RGBA
	dragging, scrubbing, moved bool
	plane                      int
	anchor, offset             vec
}

func (d *clipDesk) bind() error {
	st := d.e.store()
	obj, ok := st.Lookup(d.edit.roots[0].id)
	if !ok {
		return errors.New("the animated object was removed")
	}
	a, err := d.clip.Bind(st.Types())
	if err != nil {
		return err
	}
	a, err = a.ForTarget(d.targetName())
	if err != nil {
		return err
	}
	for _, track := range d.tracks() {
		ct, _ := st.Types().ByName(track.Component)
		if !st.Has(obj, ct.ID()) {
			return fmt.Errorf("add %s to the object first", track.Component)
		}
	}
	d.bound = a
	return nil
}

func (d *clipDesk) track() *entity.Track { return &d.tracks()[d.active] }
func (d *clipDesk) currentKey() int {
	return slices.IndexFunc(d.track().Keys, func(k entity.Key) bool { return k.Frame == d.frame })
}

func (d *clipDesk) fields(frame float64) []core.Command {
	return d.bound.Commands(nil, d.edit.roots[0].id, frame)
}

func (d *clipDesk) transform(frame float64) world.Transform {
	return d.bound.TransformAt(d.edit.roots[0].from, frame)
}

func (d *clipDesk) preview() {
	d.edit.roots[0].to = d.transform(float64(d.frame))
	d.edit.show(d.e.nodes)
	d.e.redraw()
}

func (d *clipDesk) change(merge bool, fn func()) error {
	d.pause()
	prior := d.clipState
	d.clip = d.clip.Clone()
	fn()
	if err := d.bind(); err != nil {
		d.clipState = prior
		return err
	}
	if !merge {
		d.undo = append(d.undo, prior)
		if len(d.undo) > 40 {
			d.undo = slices.Delete(d.undo, 0, 1)
		}
	}
	d.changed = true
	d.redo = nil
	d.preview()
	return nil
}

func (d *clipDesk) restore(redo bool) {
	d.pause()
	src, dst := &d.undo, &d.redo
	if redo {
		src, dst = dst, src
	}
	if len(*src) == 0 {
		return
	}
	old := d.clipState
	i := len(*src) - 1
	d.clipState = (*src)[i]
	if err := d.bind(); err != nil {
		d.clipState = old
		d.s.problem = sentence(err)
		return
	}
	*src = slices.Delete(*src, i, i+1)
	*dst = append(*dst, old)
	d.s.problem = ""
	d.preview()
}

func (d *clipDesk) setKey(value []byte, merge bool) error {
	k := entity.Key{Frame: d.frame, Value: value}
	if i := d.currentKey(); i >= 0 {
		k.Ease = d.track().Keys[i].Ease
		k.Curve = d.track().Keys[i].Curve
	}
	return d.change(merge, func() { d.track().Set(k) })
}

func (d *clipDesk) seek(frame int) {
	d.pause()
	d.frame = max(0, min(frame, d.clip.Frames-1))
	d.preview()
}

// Seeking or editing starts the next preview on the forward pass.
func (d *clipDesk) pause() { d.start, d.elapsed = time.Time{}, 0 }

func (d *clipDesk) toggle() {
	if !d.start.IsZero() {
		// Keep the cycle phase, including the direction of the return pass.
		d.start = time.Time{}
		return
	}
	if d.elapsed == 0 {
		d.from = d.frame
	}
	d.start = time.Now()
}

func (d *clipDesk) advance(now time.Time) bool {
	if d.start.IsZero() {
		return false
	}
	d.elapsed += max(0, now.Sub(d.start))
	d.start = now
	f := d.bound.FrameFrom(d.from, d.elapsed, entity.Playback{Loop: true, PingPong: d.pingPong})
	if f == d.frame {
		return false
	}
	d.frame = f
	d.preview()
	return true
}
func (d *clipDesk) key(k platform.Key, ctrl bool) bool {
	switch k {
	case platform.KeyLeft:
		d.seek(d.frame - 1)
	case platform.KeyRight:
		d.seek(d.frame + 1)
	case platform.KeySpace:
		d.toggle()
	default:
		return false
	}
	return true
}
