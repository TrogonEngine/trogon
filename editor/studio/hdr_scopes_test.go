package studio

import "testing"

func TestCameraHDRScopes(t *testing.T) {
	e, _ := libraryStudio(t, nil)
	addObject(t, e, "Camera")
	toggle := func() {
		e.paint(testSize)
		for _, b := range e.buttons {
			if b.field == "camera/hdr" {
				if !b.bounds.In(e.viewRect(testSize)) {
					t.Fatal("inaccessible HDR button", b.bounds)
				}
				e.hit(center(b.bounds), testSize, false)
				e.paint(testSize)
				return
			}
		}
		t.Fatal("missing HDR button")
	}
	toggle()
	if !e.shot.hdr || e.shot.view.waveHeight < 2 || !e.shot.stale || e.shot.size.X < 100 {
		t.Fatal("HDR scopes inactive", e.shot.size, e.shot.view.waveHeight)
	}
	toggle()
	if e.shot.hdr || e.shot.view.waveHeight != 0 || !e.shot.stale {
		t.Fatal("normal preview not restored")
	}
}
