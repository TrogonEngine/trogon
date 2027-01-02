package scene3d

import (
	"math"
	"testing"

	"github.com/qmuntal/gltf"
)

func TestMixerLayers(t *testing.T) {
	root, err := DecodeGLB(sample(t, func(d *gltf.Document) {
		animatedSample(d)
		// A cubic layer keys just the joint. It must leave morph weights alone.
		d.Animations[2].Channels = d.Animations[2].Channels[:1]
	}))
	if err != nil {
		t.Fatal(err)
	}
	m := root.Mixer
	m.Play(0)
	m.Update(.75)
	check := func(x, w float32) {
		t.Helper()
		if got := m.targets[0].node.Position[0]; math.Abs(float64(got-x)) > 1e-5 {
			t.Fatalf("joint %v want %v", got, x)
		}
		if got := m.targets[1].node.Weights[0]; math.Abs(float64(got-w)) > 1e-5 {
			t.Fatalf("weight %v want %v", got, w)
		}
	}
	check(1.5, .5)
	if !m.SetLayer(1, .5, false) || !m.SetLayer(2, .5, true) {
		t.Fatal("valid layer rejected")
	}
	check(1.375, .5)
	layers := m.Layers()
	layers[0].Weight = 0
	m.Pause()
	m.Update(.75)
	check(1.375, .5)
	m.SetLayer(1, .5, true)
	check(2.125, .75)
	if m.SetLayer(-1, 1, true) || m.SetLayer(3, 1, true) || m.SetLayer(1, 1.1, true) || m.SetLayer(1, float32(math.NaN()), true) {
		t.Fatal("invalid layer")
	}
	check(2.125, .75)
	m.SetLayer(1, 0, false)
	check(2.625, .5)
	m.Seek(0)
	check(0, 0)
	m.Resume()
	m.Update(.75)
	check(2.625, .5)
	m.CrossFade(1, 1)
	check(2.625, .5)
	m.Update(.25)
	before := m.targets[0].node.Position[0]
	m.SetLayer(2, 0, true)
	if m.targets[0].node.Position[0] == before {
		t.Fatal("layer missing during transition")
	}
	m.ClearLayers()
	if len(m.Layers()) != 0 {
		t.Fatal("layers retained")
	}
}
