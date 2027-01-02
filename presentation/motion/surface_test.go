package motion

import (
	"bytes"
	"errors"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

type textureDevice struct {
	gfx.Renderer
	fail          bool
	writes, frees int
	pixels        []byte
}

func (d *textureDevice) CreateDynamicTexture(string, uint32, uint32) (gfx.TextureID, error) {
	return 12, nil
}
func (d *textureDevice) WriteDynamicTexture(_ gfx.TextureID, b []byte) error {
	if d.fail {
		return errors.New("upload failed")
	}
	d.writes++
	d.pixels = slices.Clone(b)
	return nil
}
func (d *textureDevice) DestroyTexture(gfx.TextureID) error { d.frees++; return nil }

func TestPlayerSurface(t *testing.T) {
	p := clip(t).Player()
	d := &textureDevice{fail: true}
	if _, err := p.NewSurface(d, "board"); err == nil || d.frees != 1 {
		t.Fatal("leaked failed upload")
	}
	d.fail = false
	s, err := p.NewSurface(d, "board")
	if err != nil {
		t.Fatal(err)
	}
	i := 4 * (10*48 + 10)
	if !bytes.Equal(d.pixels[i:i+4], []byte{255, 0, 0, 128}) {
		t.Fatal("expected straight alpha", d.pixels[i:i+4])
	}
	if err := s.Update(); err != nil || d.writes != 1 {
		t.Fatal("duplicate upload")
	}
	if err := p.SetVisible("badge", false); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(); err != nil || d.writes != 2 || d.pixels[i+3] != 0 {
		t.Fatal("missed parameter change")
	}
	if s.Close() != nil || s.Close() != nil || d.frees != 2 || !errors.Is(s.Update(), gfx.ErrClosed) {
		t.Fatal("surface lifetime")
	}
}
