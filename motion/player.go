package motion

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"slices"
	"time"
)

// A Player owns its clock and parameters. Compiled pictures are immutable
// and shared by every instance until a text or colour change.
type Player struct {
	source          *Canvas
	canvas          Canvas
	layers          map[string]int
	position        int64 // frames multiplied by 1e9, including fractional progress
	first, finished bool
	frame           int
	picture         *image.RGBA
	Loop, Paused    bool
}

func (c *Canvas) Player() *Player {
	source := &Canvas{doc: c.doc.Clone(), pictures: c.pictures}
	instance := source.doc
	instance.Layers = slices.Clone(source.doc.Layers)
	p := &Player{source: source, canvas: Canvas{doc: instance, pictures: slices.Clone(c.pictures)}, layers: make(map[string]int), first: true}
	for i, l := range c.doc.Layers {
		if l.Parameter != "" {
			p.layers[l.Parameter] = i
		}
	}
	return p
}

func (p *Player) Frame() int     { return p.frame }
func (p *Player) Finished() bool { return p.finished }

const unit = int64(time.Second)

func (p *Player) move(pos int64) {
	p.position = pos
	if n := int(pos / unit); n != p.frame {
		p.picture = nil
		p.frame = n
	}
}

// Seek moves silently, even while paused. Restart includes frame-zero cues
// on the next advance and retains the current parameter values.
func (p *Player) Seek(frame int) error {
	if frame < 0 || frame >= p.source.doc.Frames {
		return errors.New("frame outside composition")
	}
	p.move(int64(frame) * unit)
	p.finished, p.first = false, false
	return nil
}

func (p *Player) Restart() { p.move(0); p.finished, p.first = false, true }

// Advance uses integer time. It emits all crossed events in order, even if
// the game presents fewer frames than the composition. Very large batches
// are refused before moving the clock so the caller can split the step.
func (p *Player) Advance(dt time.Duration) ([]Event, error) {
	d := &p.source.doc
	period := int64(d.Frames) * unit
	if dt < 0 || int64(dt) > (math.MaxInt64-period)/int64(d.FPS) {
		return nil, errors.New("invalid playback step")
	}
	if p.Paused || p.finished {
		return nil, nil
	}
	end := p.position + int64(dt)*int64(d.FPS)
	if !p.Loop {
		end = min(end, period-1)
	}
	var out []Event
	if len(d.Events) > 0 {
		from := p.frame + 1
		if p.first {
			from = 0
		}
		start, _ := d.eventIndex(from)
		stop, _ := d.eventIndex(int(end%period/unit) + 1)
		cycles := end / period
		count := cycles*int64(len(d.Events)) + int64(stop-start)
		if count > 65536 {
			return nil, errors.New("too many events in one playback step")
		}
		if count > 0 {
			out = make([]Event, 0, count)
			for range cycles {
				out = append(out, d.Events[start:]...)
				start = 0
			}
			out = append(out, d.Events[start:stop]...)
		}
	}
	p.first = false
	if !p.Loop {
		p.finished = p.position+int64(dt)*int64(d.FPS) >= period
	}
	p.move(end % period)
	return out, nil
}

// Image returns a cached premultiplied HUD frame. Treat it as read-only.
func (p *Player) Image() *image.RGBA {
	if p.picture == nil {
		p.picture = p.canvas.Frame(p.frame)
	}
	return p.picture
}

// Draw composites the current frame into a HUD at the requested top left.
func (p *Player) Draw(dst draw.Image, at image.Point) {
	src := p.Image()
	draw.Draw(dst, src.Rect.Add(at), src, src.Rect.Min, draw.Over)
}

func (p *Player) change(name string, redraw bool, fn func(*Layer) error) error {
	i, ok := p.layers[name]
	if !ok {
		return fmt.Errorf("unknown motion parameter %q", name)
	}
	l := p.canvas.doc.Layers[i]
	if err := fn(&l); err != nil {
		return err
	}
	if redraw {
		img, err := l.picture(nil)
		if err != nil {
			return err
		}
		pixels := img.Bounds().Dx() * img.Bounds().Dy()
		for j, pic := range p.canvas.pictures {
			if i != j {
				pixels += pic.Bounds().Dx() * pic.Bounds().Dy()
			}
		}
		if pixels > 32000000 {
			return errors.New("layers exceed 32 megapixels")
		}
		p.canvas.pictures[i] = img
	}
	p.canvas.doc.Layers[i] = l
	p.picture = nil
	return nil
}

func (p *Player) SetText(name, value string) error {
	return p.change(name, true, func(l *Layer) error {
		if l.Kind != "text" {
			return fmt.Errorf("%s is not text", name)
		}
		l.Text = value
		return nil
	})
}

func (p *Player) SetColor(name string, value color.NRGBA) error {
	return p.change(name, true, func(l *Layer) error {
		if l.Kind == "image" {
			return fmt.Errorf("%s uses image colours", name)
		}
		l.Color = value
		return nil
	})
}

func (p *Player) SetVisible(name string, visible bool) error {
	return p.change(name, false, func(l *Layer) error { l.Hidden = !visible; return nil })
}

// SetTransform applies offsets and multipliers to the authored keys. Each
// call starts from the authored transform, so repeated updates never drift.
func (p *Player) SetTransform(name string, dx, dy, degrees, scale, opacity float64) error {
	return p.change(name, false, func(l *Layer) error {
		if !(scale > 0 && scale <= 100 && opacity >= 0 && opacity <= 1 && math.Abs(dx) < 1e6 && math.Abs(dy) < 1e6 && math.Abs(degrees) < 1e6) {
			return errors.New("invalid motion transform")
		}
		keys := slices.Clone(p.source.doc.Layers[p.layers[name]].Keys)
		for i := range keys {
			k := &keys[i]
			k.X += dx
			k.Y += dy
			k.Rotation += degrees
			k.Scale *= scale
			k.Opacity *= opacity
			if k.Scale > 100 || k.Scale <= 0 {
				return errors.New("invalid layer scale")
			}
		}
		l.Keys = keys
		return nil
	})
}

func (p *Player) Reset(name string) error {
	i, ok := p.layers[name]
	if !ok {
		return fmt.Errorf("unknown motion parameter %q", name)
	}
	p.canvas.doc.Layers[i] = p.source.doc.Layers[i].Clone()
	p.canvas.pictures[i] = p.source.pictures[i]
	p.picture = nil
	return nil
}
