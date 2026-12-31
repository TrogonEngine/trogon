package studio

import (
	"errors"
	"fmt"
	"slices"

	"github.com/trogonengine/trogon/animation/entity"
	"github.com/trogonengine/trogon/core/contracts/platform"
)

// The clipboard belongs to the Studio window so a track can move between
// clips and objects. The scene's object clipboard stays independent.
type keyClipboard struct {
	fps  int
	keys []entity.Key
}

func (d *clipDesk) copyKeys(all bool) error {
	d.pause()
	keys := d.track().Keys
	if !all {
		i := d.currentKey()
		if i < 0 {
			return errors.New("move to a key before copying")
		}
		keys = keys[i : i+1]
	}
	copied := slices.Clone(keys)
	for i := range copied {
		copied[i].Value = slices.Clone(copied[i].Value)
	}
	d.e.animationKeys = keyClipboard{d.clip.FPS, copied}
	d.e.status = fmt.Sprintf("Copied %d animation keys", len(copied))
	return nil
}

func (d *clipDesk) pasteKeys() error {
	c := d.e.animationKeys
	if len(c.keys) == 0 {
		return errors.New("copy animation keys first")
	}
	keys := slices.Clone(c.keys)
	for i, k := range c.keys {
		delta := k.Frame - c.keys[0].Frame
		f := d.frame + (delta*d.clip.FPS+c.fps/2)/c.fps
		if i > 0 && f <= keys[i-1].Frame {
			return errors.New("keys overlap at this frame rate")
		}
		keys[i].Frame = f
	}
	// Merge in order. Pasted keys replace existing keys at the same frame.
	return d.change(false, func() {
		d.clip.Frames = max(d.clip.Frames, keys[len(keys)-1].Frame+1)
		old := d.track().Keys
		merged := make([]entity.Key, 0, len(keys)+len(old))
		for _, k := range keys {
			for len(old) > 0 && old[0].Frame < k.Frame {
				merged = append(merged, old[0])
				old = old[1:]
			}
			if len(old) > 0 && old[0].Frame == k.Frame {
				old = old[1:]
			}
			k.Value = slices.Clone(k.Value)
			merged = append(merged, k)
		}
		d.track().Keys = append(merged, old...)
	})
}

func (d *clipDesk) clipboardShortcuts() {
	key := d.s.key
	d.s.key = func(k platform.Key, ctrl bool) bool {
		if !ctrl || (k != platform.KeyC && k != platform.KeyV) {
			return key(k, ctrl)
		}
		d.s.problem = ""
		var err error
		if k == platform.KeyC {
			err = d.copyKeys(d.e.access.shift)
		} else {
			err = d.pasteKeys()
		}
		if err != nil {
			d.s.problem = sentence(err)
		}
		return true
	}
}
