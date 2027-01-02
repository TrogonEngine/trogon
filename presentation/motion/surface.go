package motion

import (
	"errors"
	"image"
	"image/draw"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Surface binds the same Player as a HUD to a mesh. Set the material's
// BaseColor or Emissive texture to Texture. Use it between render frames.
type Surface struct {
	Texture  gfx.TextureID
	r        gfx.Renderer
	device   gfx.DynamicTextures
	player   *Player
	shown    *image.RGBA
	straight *image.NRGBA
}

// NewSurface uploads the player's current frame. Stop using the material
// before calling Close. Closing a surface leaves its player usable.
func (p *Player) NewSurface(r gfx.Renderer, label string) (*Surface, error) {
	dev, ok := r.(gfx.DynamicTextures)
	if !ok {
		return nil, gfx.ErrUnsupported
	}
	d := &p.source.doc
	id, err := dev.CreateDynamicTexture(label, uint32(d.Width), uint32(d.Height))
	if err != nil {
		return nil, err
	}
	s := &Surface{Texture: id, r: r, device: dev, player: p, straight: image.NewNRGBA(image.Rect(0, 0, d.Width, d.Height))}
	if err := s.Update(); err != nil {
		return nil, errors.Join(err, s.Close())
	}
	return s, nil
}

// Update uploads only changed pictures. Advance the player separately so
// a single clock drives cues, the HUD and any number of materials.
func (s *Surface) Update() error {
	if s.player == nil {
		return gfx.ErrClosed
	}
	pic := s.player.Image()
	if s.shown == pic {
		return nil
	}
	// Draw targets use premultiplied alpha. Material samplers need straight RGB.
	draw.Draw(s.straight, pic.Rect, pic, pic.Rect.Min, draw.Src)
	if err := s.device.WriteDynamicTexture(s.Texture, s.straight.Pix); err != nil {
		return err
	}
	s.shown = pic
	return nil
}

func (s *Surface) Close() error {
	if s.player == nil {
		return nil
	}
	if err := s.r.DestroyTexture(s.Texture); err != nil {
		return err
	}
	*s = Surface{}
	return nil
}
