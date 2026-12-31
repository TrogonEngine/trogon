// Package motion renders transparent, keyframed title cards and overlays.
package motion

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io/fs"
	"math"
	"slices"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/f64"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

type Document struct {
	Width, Height, FPS, Frames int
	Layers                     []Layer
	Events                     []Event `json:",omitempty"`
}

// Kind is text, box, path (a closed polygon) or image (a project PNG).
// Paths and boxes have a local Width and Height. Size is text height in px.
type Layer struct {
	Parameter           string `json:",omitempty"`
	Kind, Text, File    string
	Width, Height, Size int
	Color               color.NRGBA
	Path                [][2]float32
	Keys                []Key
	Hidden              bool `json:",omitempty"`
	Locked              bool `json:",omitempty"`
}

// X and Y locate the layer centre. Rotation is clockwise in degrees.
type Key struct {
	Frame                          int
	X, Y, Rotation, Opacity, Scale float64
	Ease                           Ease `json:",omitempty"`
}

func (l *Layer) Set(k Key) {
	i, ok := l.find(k.Frame)
	if ok {
		l.Keys[i] = k
	} else {
		l.Keys = slices.Insert(l.Keys, i, k)
	}
}

func valid(w, h int) bool { return w > 0 && h > 0 && w <= 4096 && h <= 4096 && w*h <= 9000000 }

func (l Layer) picture(files fs.FS) (image.Image, error) {
	ink := image.NewUniform(l.Color)
	switch l.Kind {
	case "image":
		if !fs.ValidPath(l.File) || files == nil {
			return nil, errors.New("expected a project PNG")
		}
		f, err := files.Open(l.File)
		if err != nil {
			return nil, err
		}
		cfg, err := png.DecodeConfig(f)
		f.Close()
		if err != nil || !valid(cfg.Width, cfg.Height) {
			return nil, errors.New("invalid or oversized PNG")
		}
		f, err = files.Open(l.File)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		return png.Decode(f)
	case "text":
		if l.Size < 1 || l.Size > 512 || l.Text == "" || len(l.Text) > 512 {
			return nil, errors.New("use a short title and size 1–512")
		}
		ft, err := opentype.Parse(goregular.TTF)
		if err != nil {
			return nil, err
		}
		face, err := opentype.NewFace(ft, &opentype.FaceOptions{Size: float64(l.Size), DPI: 72})
		if err != nil {
			return nil, err
		}
		defer face.Close()
		bounds, _ := font.BoundString(face, l.Text)
		w, h := (bounds.Max.X-bounds.Min.X).Ceil()+2, (bounds.Max.Y-bounds.Min.Y).Ceil()+2
		if !valid(w, h) {
			return nil, errors.New("title too wide")
		}
		out := image.NewRGBA(image.Rect(0, 0, w, h))
		d := font.Drawer{Dst: out, Src: ink, Face: face, Dot: fixed.P(1, 1).Sub(bounds.Min)}
		d.DrawString(l.Text)
		return out, nil
	case "box", "path":
		if !valid(l.Width, l.Height) {
			return nil, errors.New("invalid shape dimensions")
		}
		out := image.NewRGBA(image.Rect(0, 0, l.Width, l.Height))
		if l.Kind == "box" {
			draw.Draw(out, out.Rect, ink, image.Point{}, draw.Src)
		} else {
			if len(l.Path) < 3 || len(l.Path) > 4096 {
				return nil, errors.New("a path needs 3–4096 points")
			}
			for _, pt := range l.Path {
				if !(math.Abs(float64(pt[0])) < 1e6 && math.Abs(float64(pt[1])) < 1e6) {
					return nil, errors.New("invalid path point")
				}
			}
			r := vector.NewRasterizer(l.Width, l.Height)
			r.MoveTo(l.Path[0][0], l.Path[0][1])
			for _, p := range l.Path[1:] {
				r.LineTo(p[0], p[1])
			}
			r.ClosePath()
			r.Draw(out, out.Rect, ink, image.Point{})
		}
		return out, nil
	}
	return nil, fmt.Errorf("unknown layer %q", l.Kind)
}

type Canvas struct {
	doc      Document
	pictures []image.Image
}

func (d Document) Compile(files fs.FS) (*Canvas, error) {
	if !valid(d.Width, d.Height) || d.FPS < 1 || d.FPS > 120 || d.Frames < 1 || d.Frames > 36000 || len(d.Layers) < 1 || len(d.Layers) > 128 {
		return nil, errors.New("invalid canvas, timing or layer count")
	}
	if err := d.validateNames(); err != nil {
		return nil, err
	}
	// Studio edits keys while dragging. Playback takes a separate snapshot.
	c := &Canvas{doc: d}
	pixels := 0
	for i, l := range d.Layers {
		if len(l.Keys) == 0 {
			return nil, fmt.Errorf("layer %d has no keys", i+1)
		}
		last := -1
		for _, k := range l.Keys {
			if !k.Ease.valid() || !(k.Frame > last && k.Frame < d.Frames && k.Scale > 0 && k.Scale <= 100 && k.Opacity >= 0 && k.Opacity <= 1 && math.Abs(k.Rotation) < 1e6 && math.Abs(k.X) < 1e6 && math.Abs(k.Y) < 1e6) {
				return nil, fmt.Errorf("invalid key on layer %d", i+1)
			}
			last = k.Frame
		}
		pic, err := l.picture(files)
		if err != nil {
			return nil, err
		}
		pixels += pic.Bounds().Dx() * pic.Bounds().Dy()
		if pixels > 32000000 {
			return nil, errors.New("layers exceed 32 megapixels")
		}
		c.pictures = append(c.pictures, pic)
	}
	return c, nil
}

func (c *Canvas) Frame(frame int) *image.RGBA {
	return c.render(frame, c.doc.Width, c.doc.Height, 1)
}

// Preview fits the canvas into the requested bounds without allocating a
// full export frame. It reuses the source pictures compiled for playback.
func (c *Canvas) Preview(frame, width, height int) *image.RGBA {
	scale := min(1., float64(max(1, width))/float64(c.doc.Width), float64(max(1, height))/float64(c.doc.Height))
	w, h := max(1, int(math.Round(float64(c.doc.Width)*scale))), max(1, int(math.Round(float64(c.doc.Height)*scale)))
	return c.render(frame, w, h, scale)
}

func (c *Canvas) render(frame, width, height int, scale float64) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, width, height))
	for i, l := range c.doc.Layers {
		if l.Hidden {
			continue
		}
		k := l.At(frame)
		k.Scale *= scale
		k.X *= scale
		k.Y *= scale
		if k.Opacity == 0 {
			continue
		}
		src := c.pictures[i]
		r := src.Bounds()
		sin, cos := math.Sincos(k.Rotation * math.Pi / 180)
		a, b := k.Scale*cos, k.Scale*sin
		u, v := float64(r.Dx())*.5, float64(r.Dy())*.5
		m := f64.Aff3{a, -b, k.X - a*u + b*v, b, a, k.Y - b*u - a*v}
		opt := &xdraw.Options{SrcMask: image.NewUniform(color.Alpha{A: uint8(k.Opacity*255 + .5)})}
		xdraw.BiLinear.Transform(dst, m, src, r, draw.Over, opt)
	}
	return dst
}
