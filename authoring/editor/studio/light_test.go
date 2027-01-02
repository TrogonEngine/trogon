package studio

import (
	"crypto/sha256"
	"image"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestLightPanel(t *testing.T) {
	a := openCharacterForTest(t, "mesh.character")
	c := &a.s.char
	pixels := func() [32]byte { return sha256.Sum256(c.mesh.img.Pix) }
	original := pixels()
	a.key(platform.KeyH, false, 1)
	if !c.showLight || pixels() != original {
		t.Fatal("opening panel altered mesh")
	}
	a.nudge("light/Side", 0, 1)
	if pixels() == original {
		t.Fatal("no lighting change")
	}
	side := pixels()
	a.nudge("light/yaw", 1, 1)
	a.nudge("light/pitch", -1, 1)
	a.nudge("light/ambient", 1, 1)
	l := c.mesh.lighting.settings()
	if l.yaw != 78 || l.pitch != 20 || l.ambient != .33 || pixels() == side {
		t.Fatal(l)
	}
	a.key(keyPlay, false, 1)
	a.key(platform.KeySpace, false, 1)
	before := pixels()
	a.nudge("light/Back", 0, 1)
	if pixels() == before || c.aud == nil || !c.aud.Paused() {
		t.Fatal("paused lighting")
	}
	a.key(keyPlay, false, 1)
	a.nudge("light/Default", 0, 1)
	if pixels() != original || c.ed.Dirty() || c.ed.Records() != 0 {
		t.Fatal("preview settings changed character")
	}
	for _, size := range []image.Point{{960, 600}, {1440, 900}} {
		a.s.paintAt(size, size.Mul(2))
		if c.mesh.img.Bounds().Empty() {
			t.Fatal("no preview")
		}
	}
	a.key(platform.KeyH, false, 1)
	if c.showLight {
		t.Fatal("lighting stayed open")
	}
}
