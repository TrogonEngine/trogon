//go:build agentapi

package clipreview

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

func TestAnimationReviewSession(t *testing.T) {
	d := sample(t)
	s, err := Open(d)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	g := core.NewTaskGroup(t.Context(), "review", nil)
	defer func() {
		if err := g.Shutdown(5 * time.Second); err != nil {
			t.Error(err)
		}
	}()
	if err = g.Go("share", s.Serve); err != nil {
		t.Fatal(err)
	}
	inspect := map[string]json.RawMessage{"op": json.RawMessage(`"inspect"`)}
	data, err := Call(s.Dir, inspect)
	var read Draft
	if err != nil || json.Unmarshal(data, &read) != nil || read.Target != "Left" || read.Revision != d.Revision {
		t.Fatalf("inspect %s %v", data, err)
	}
	args := map[string]json.RawMessage{"op": json.RawMessage(`"propose"`), "name": json.RawMessage(`"Flicker"`), "keys": json.RawMessage(`[{"track":0,"frame":3,"value":5}]`)}
	if _, err := Call(s.Dir, args); err == nil {
		t.Fatal("accepted missing revision")
	}
	args["revision"], _ = json.Marshal(read.Revision)
	data, err = Call(s.Dir, args)
	if err != nil || !strings.Contains(string(data), "queued") {
		t.Fatalf("propose %s %v", data, err)
	}
	p := <-s.Pending
	if p.Name != "Flicker" || len(p.Clip.Tracks[0].Keys) != 2 {
		t.Fatalf("received %+v", p)
	}
	if err := g.Shutdown(5 * time.Second); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.Dir); !os.IsNotExist(err) {
		t.Fatalf("session left behind: %v", err)
	}
	if _, err := Call(s.Dir, inspect); err == nil {
		t.Fatal("closed session still available")
	}
}
