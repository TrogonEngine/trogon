// Package framepipe transports one requested frame at a time. Only the host
// chooses allocation sizes. Stdout from an unrelated executable fails closed.
package framepipe

import (
	"encoding/binary"
	"errors"
	"image"
	"io"

	"github.com/trogonengine/trogon/authoring/editor/preview/control"
	"github.com/trogonengine/trogon/foundation/core"
)

const MaxEvents = 1024
const frameMagic = 0x31464754 // TGF1

var ErrFrame = errors.New("invalid Go preview frame")

type header struct {
	Magic, Sequence, Width, Height, Count uint32
}

// Valid allows a view as large as an 8K monitor.
func Valid(size image.Point) bool {
	return size.X > 0 && size.Y > 0 && size.X <= 8192 && size.Y <= 8192 && size.X*size.Y <= 8192*4320
}

func buffer(img *image.RGBA, size image.Point) *image.RGBA {
	if img == nil || img.Rect.Size() != size {
		return image.NewRGBA(image.Rectangle{Max: size})
	}
	return img
}

// Request sends inputs and receives a complete matching RGBA8 reply.
func Request(in io.Writer, out io.Reader, seq uint32, size image.Point, events []core.InputEvent, img *image.RGBA, command Command) (*image.RGBA, []control.Status, error) {
	if !Valid(size) || len(events) > MaxEvents {
		return nil, nil, ErrFrame
	}
	h := header{frameMagic, seq, uint32(size.X), uint32(size.Y), uint32(len(events))}
	order := binary.LittleEndian
	if err := binary.Write(in, order, h); err != nil {
		return nil, nil, err
	}
	if err := binary.Write(in, order, command); err != nil {
		return nil, nil, err
	}
	if len(events) > 0 {
		if err := binary.Write(in, order, events); err != nil {
			return nil, nil, err
		}
	}
	var response header
	if err := binary.Read(out, order, &response); err != nil {
		return nil, nil, err
	}
	if response != h {
		return nil, nil, ErrFrame
	}
	rows, err := readReport(out)
	if err != nil {
		return nil, nil, err
	}
	img = buffer(img, size)
	_, err = io.ReadFull(out, img.Pix)
	return img, rows, err
}

// Serve lends a packed image to draw for the duration of each call. The game's
// time is slow times slower than that of the clock.
func Serve(in io.Reader, out io.Writer, draw func(img *image.RGBA, events []core.InputEvent, slow int) error, workers ...control.Worker) error {
	return ServeWithState(in, out, draw, nil, workers...)
}

// ServeWithState optionally handles a checkpoint between frame requests.
func ServeWithState(in io.Reader, out io.Writer, draw func(img *image.RGBA, events []core.InputEvent, slow int) error, state *State, workers ...control.Worker) error {
	if state != nil && (state.Capture == nil || state.Restore == nil) {
		return ErrFrame
	}
	registry, err := register(workers)
	if err != nil {
		return err
	}
	var img *image.RGBA
	var events []core.InputEvent
	order := binary.LittleEndian
	var opened, restored bool
	seq := uint32(1)
	for {
		var h header
		err := binary.Read(in, order, &h)
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		switch h.Magic {
		case openMagic:
			if opened || seq != 1 || h != (header{Magic: openMagic}) {
				return ErrFrame
			}
			opened = true
			if state != nil {
				h.Count = 1
			}
			if err := binary.Write(out, order, h); err != nil {
				return err
			}
			continue
		case restoreMagic:
			if !opened || restored || seq != 1 || state == nil {
				return ErrFrame
			}
			data, err := readState(in, h)
			if err != nil {
				return err
			}
			if err := state.Restore(data); err != nil {
				return err
			}
			restored = true
			continue
		case captureMagic:
			if !opened || seq == 1 || state == nil || h != (header{Magic: captureMagic}) {
				return ErrFrame
			}
			if err := state.capture(out); err != nil {
				return err
			}
			continue
		}
		size := image.Pt(int(h.Width), int(h.Height))
		if h.Magic != frameMagic || h.Sequence != seq || !Valid(size) || h.Count > MaxEvents {
			return ErrFrame
		}
		seq++
		var cmd Command
		if err := binary.Read(in, order, &cmd); err != nil {
			return err
		}
		if int(h.Count) > cap(events) {
			events = make([]core.InputEvent, h.Count)
		}
		events = events[:h.Count]
		if h.Count > 0 {
			if err := binary.Read(in, order, events); err != nil {
				return err
			}
		}
		if err := registry.execute(cmd); err != nil {
			return err
		}
		img = buffer(img, size)
		if err := draw(img, events, max(1, registry.slow)); err != nil {
			return err
		}
		if err := binary.Write(out, order, h); err != nil {
			return err
		}
		if err := writeReport(out, registry.report()); err != nil {
			return err
		}
		if _, err := out.Write(img.Pix); err != nil {
			return err
		}
	}
}
