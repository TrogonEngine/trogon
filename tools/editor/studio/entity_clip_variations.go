package studio

import (
	"errors"
	"fmt"
	"slices"

	"github.com/trogonengine/trogon/actors/animation/entity"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

type clipVariation struct {
	slot  int
	name  string
	clip  entity.Clip
	bound *entity.Animation
}

func (d *clipDesk) keepVariation(name string) error {
	if len(name) == 0 || len(name) > 64 {
		return errors.New("enter a variation name up to 64 bytes")
	}
	if len(d.variations) >= 12 {
		return errors.New("discard a variation before keeping another")
	}
	for _, v := range d.variations {
		if v.name == name {
			return errors.New("that name is already in use")
		}
	}
	d.comparing = &clipVariation{d.slot, name, d.clip.Clone(), d.bound}
	d.variations = append(d.variations, d.comparing)
	return nil
}

// Compare the same instant even if the working frame rate has changed.
func (d *clipDesk) comparisonFrame() float64 {
	return float64(d.frame) * float64(d.comparing.clip.FPS) / float64(d.clip.FPS)
}

func (v *clipVariation) tracks() []entity.Track {
	if v.slot == 0 {
		return v.clip.Tracks
	}
	return v.clip.Targets[v.slot-1].Tracks
}

func (d *clipDesk) comparisonTrack() int {
	t := d.track()
	return slices.IndexFunc(d.comparing.tracks(), func(other entity.Track) bool {
		return other.Component == t.Component && other.Field == t.Field
	})
}

func (d *clipDesk) acceptVariation(all bool) error {
	v := d.comparing
	if v == nil {
		return errors.New("choose a variation first")
	}
	if all {
		return d.change(false, func() {
			d.frame = min(v.clip.Frames-1, int(d.comparisonFrame()+0.5))
			d.active = max(0, d.comparisonTrack())
			d.slot = v.slot
			d.clip = v.clip.Clone()
		})
	}
	i := d.comparisonTrack()
	if i < 0 {
		return errors.New("the variation has no matching track")
	}
	if v.clip.FPS != d.clip.FPS {
		return errors.New("frame rates differ. Restore the whole variation or match its frame rate first")
	}
	return d.change(false, func() {
		track := entity.Clip{Tracks: []entity.Track{v.tracks()[i]}}.Clone().Tracks[0]
		d.tracks()[d.active] = track
		d.clip.Frames = max(d.clip.Frames, track.Keys[len(track.Keys)-1].Frame+1)
	})
}

func (d *clipDesk) compareVariations() {
	d.pause()
	back := func() { d.e.showSheet(d.s); d.preview() }
	s := &sheet{name: "clip-variations", title: "Compare variations", note: "The green pose shows the variation at the same time.", back: back}
	s.rows = func(string) []sheetRow {
		rows := []sheetRow{{label: "Stop comparing", do: func() { d.comparing = nil; back() }}}
		for _, v := range d.variations {
			rows = append(rows, sheetRow{label: v.name, note: fmt.Sprintf("%d tracks · %d frames · %d fps", len(v.tracks()), v.clip.Frames, v.clip.FPS), mark: v == d.comparing, do: func() { d.comparing = v; back() }})
		}
		return rows
	}
	d.e.showSheet(s)
}

func (d *clipDesk) variationValue(i int) string {
	v := d.comparing.bound.Commands(nil, d.edit.roots[0].id, d.comparisonFrame())[i].Value
	return string(world.AppendJSONValue(nil, v))
}
