package studio

import (
	"image"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

// The hierarchy lists new objects in the order they were added.
func TestNewObjectsGoLast(t *testing.T) {
	s := hierarchyStudio(t)
	for range 4 {
		addObject(t, s, "Cube")
	}
	var names []string
	for _, r := range s.treeRows() {
		if n := s.nodes[r.index]; strings.HasPrefix(n.name, "Cube") {
			names = append(names, n.name)
		}
	}
	if !slices.Equal(names, []string{"Cube", "Cube 2", "Cube 3", "Cube 4"}) {
		t.Fatal(names)
	}
}

func TestViewTools(t *testing.T) {
	s := hierarchyStudio(t)
	for _, size := range []image.Point{{1280, 800}, {960, 600}} {
		s.paint(size)
		var tools []button
		for _, b := range s.buttons {
			if strings.HasPrefix(b.field, "transform/") {
				tools = append(tools, b)
			}
		}
		if len(tools) != 7 {
			t.Fatal(size, len(tools), "tools")
		}
		for _, a := range tools {
			if !a.bounds.In(s.viewRect(size)) || a.tip == "" {
				t.Fatal(size, a.name, a.bounds)
			}
			for _, b := range s.buttons {
				if b.field != a.field && b.field != "" && b.bounds.Overlaps(a.bounds) {
					t.Fatal(size, a.name, "is under", b.field)
				}
			}
		}
	}
	pressField(t, s, "transform/Scale", 0)
	if s.handles != scaleHandle {
		t.Fatal("scale tool")
	}
	pressField(t, s, "transform/pivot", 0)
	if !s.localPivot {
		t.Fatal("local axes")
	}
}

// Empties, lights and cameras show an icon that a click selects.
func TestBadges(t *testing.T) {
	s := hierarchyStudio(t)
	s.paint(testSize)
	spots := s.badges(testSize)
	if len(spots) != len(s.nodes) {
		t.Fatal(len(spots), "icons for", len(s.nodes), "empties")
	}
	for want, n := range map[string]node{"light": {light: new(gfx.SceneLight)}, "camera": {camera: true}, "transform-gizmo": {}, "": {holds: true}} {
		if got := n.badge(); got != want {
			t.Fatal(got, want)
		}
	}
	addObject(t, s, "Cube")
	if s.nodes[s.selected].badge() != "" {
		t.Fatal("a cube needs no icon")
	}
	s.execute(platform.KeyEscape, false)
	spot := s.badges(testSize)[0]
	if got := s.badgeAt(spot.at, testSize); got != spot.index {
		t.Fatal(got, spot)
	}
	opts := s.options()
	opts.Axes3D = false
	s.prefs = &opts
	if len(s.badges(testSize)) != 0 {
		t.Fatal("icons stay with the view buttons off")
	}
}
