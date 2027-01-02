package clipreview

import (
	"encoding/json"
	"testing"

	"github.com/trogonengine/trogon/actors/animation/entity"
)

func sample(t *testing.T) Draft {
	t.Helper()
	track := func(field string) entity.Track {
		return entity.Track{Component: "Lamp", Field: field, Keys: []entity.Key{{Frame: 0, Value: json.RawMessage("1"), Ease: "hold"}}}
	}
	c := entity.Clip{FPS: 30, Frames: 20, Tracks: []entity.Track{track("color")}, Targets: []entity.Target{{Name: "Left", Tracks: []entity.Track{track("power")}}}}
	d, err := Snapshot(c, "Left")
	if err != nil {
		t.Fatal(err)
	}
	c.Targets[0].Tracks[0].Keys[0].Value[0] = '9'
	if len(d.Clip.Targets) != 0 || d.Clip.Tracks[0].Field != "power" || string(d.Clip.Tracks[0].Keys[0].Value) != "1" {
		t.Fatalf("draft leaked data or mutable keys: %+v", d)
	}
	return d
}

func TestPropose(t *testing.T) {
	d := sample(t)
	req, err := parse([]byte(`{"op":"propose","revision":"` + d.Revision + `","name":"Glow","keys":[{"track":0,"frame":7,"value":8},{"track":0,"frame":0,"value":3}]}`))
	if err != nil {
		t.Fatal(err)
	}
	p, err := d.propose(req)
	if err != nil {
		t.Fatal(err)
	}
	keys := p.Clip.Tracks[0].Keys
	if len(keys) != 2 || keys[0].Ease != "hold" || string(keys[0].Value) != "3" || keys[1].Frame != 7 || len(p.Changes) != 2 || p.Changes[1] != "Change Lamp.power at frame 0  1 -> 3" {
		t.Fatalf("proposal %+v", p)
	}
	req.Keys[1].Value = nil
	req.Keys[1].Delete = true
	del, err := d.propose(req)
	if err != nil || len(del.Clip.Tracks[0].Keys) != 1 || del.Clip.Tracks[0].Keys[0].Frame != 7 {
		t.Fatalf("delete %+v %v", del, err)
	}
	req.Revision = "stale"
	if _, err := d.propose(req); err == nil {
		t.Fatal("accepted old revision")
	}
	if keys := d.Clip.Tracks[0].Keys; len(keys) != 1 || string(keys[0].Value) != "1" {
		t.Fatal("changed snapshot")
	}
}

func TestRejectInvalidEdits(t *testing.T) {
	d := sample(t)
	for _, keys := range []string{
		`{"frame":1,"value":1}`, `{"track":0,"value":1}`, `{"track":0,"frame":20,"value":1}`,
		`{"track":0,"frame":0,"delete":true}`, `{"track":0,"frame":0,"value":null}`,
		`{"track":0,"frame":1,"value":1},{"track":0,"frame":1,"value":2}`,
		`{"track":0,"frame":1,"value":1,"field":"color"}`,
	} {
		req, err := parse([]byte(`{"op":"propose","revision":"` + d.Revision + `","name":"Glow","keys":[` + keys + `]}`))
		if err == nil {
			_, err = d.propose(req)
		}
		if err == nil {
			t.Errorf("accepted %s", keys)
		}
	}
}
