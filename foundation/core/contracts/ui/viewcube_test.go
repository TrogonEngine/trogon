package ui

import (
	"image"
	"testing"
)

// Head-on, only the facing side is visible; at a three-quarter view three
// faces show, back to front, and a hit picks the front-most face.
func TestViewCube(t *testing.T) {
	p := Editor{Width: 1440, Height: 900, Orientation: [3][3]float32{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}}
	faces := p.ViewCube()
	if len(faces) != 1 || faces[0].Face != 4 || faces[0].Facing != 1 {
		t.Fatal(faces)
	}
	c := ViewCubeCenter(p.Dock.Viewport(p.Width, p.Height))
	if p.ViewCubeHit(c) != 4 || p.ViewCubeHit(c.Add(image.Pt(ViewCubeHalf+3, 0))) != -1 {
		t.Fatal("head-on hit")
	}
	// Yaw 45 degrees right and pitch 30 down: +X, +Y and +Z face the camera.
	const s, h = .7071, .5
	p.Orientation = [3][3]float32{{s, -s * h, s * .866}, {0, .866, h}, {-s, -s * h, s * .866}}
	faces = p.ViewCube()
	if len(faces) != 3 {
		t.Fatal(faces)
	}
	for i := 1; i < len(faces); i++ {
		if faces[i].Facing < faces[i-1].Facing {
			t.Fatal("not back to front", faces)
		}
	}
	top := p.ViewCubeHit(c.Add(image.Pt(0, -ViewCubeHalf/2-6)))
	if top != 2 {
		t.Fatal("top face hit", top)
	}
	p.Playing = true
	if p.ViewCube() != nil || p.ViewCubeHit(c) != -1 {
		t.Fatal("cube shown during Play")
	}
}
