package effects

import "testing"

func TestTrackFolders(t *testing.T) {
	g := Showcase()
	n := len(g.Clips)
	if err := g.Nest("Weather/Rain", g); err != nil {
		t.Fatal(err)
	}
	if len(g.Preview(nil, "Weather").Clips) != n || len(g.Preview(map[string]bool{"Weather": true}, "").Clips) != n {
		t.Fatal("filter")
	}
	g.Clips[n].Size[0].Value = 10
	if g.Clips[0].Size[0].Value == 10 {
		t.Fatal("aliased")
	}
}
