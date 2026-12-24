package gfx

import "testing"

func TestDisplacementLimits(t *testing.T) {
	good := SurfaceGraph{Displacement: .1, Midlevel: .5, UVScale: 2}
	if err := good.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*SurfaceGraph){
		"negative":    func(g *SurfaceGraph) { g.Displacement = -1 },
		"midlevel":    func(g *SurfaceGraph) { g.Midlevel = 2 },
		"triplanar":   func(g *SurfaceGraph) { g.Triplanar = true },
		"stochastic":  func(g *SurfaceGraph) { g.Stochastic = true },
		"parallax":    func(g *SurfaceGraph) { g.Parallax = .1 },
		"an interior": func(g *SurfaceGraph) { g.Interior = &Interior{} },
	} {
		g := good
		change(&g)
		if g.Validate() == nil {
			t.Errorf("a displacement with %s passes", name)
		}
	}
}
