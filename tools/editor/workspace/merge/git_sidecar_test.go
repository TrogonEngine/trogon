package merge

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strconv"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
)

func gitStage(t *testing.T, x, y, z int) []byte {
	t.Helper()
	input := fmt.Sprintf(`{"schema_version":1,"entities":[{"id":%q,"components":{"unknown":{"a/b~":%d,"y":%d,"z":%d},"worldtest.body":{"mass":2,"folder":3}}}]}`, worldtest.ID(1).String(), x, y, z)
	// scenefmt treats game components as opaque.
	types := world.NewTypes()
	sc, err := world.ParseScene([]byte(input), types, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := world.MarshalScene(sc, types)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestGitSidecar(t *testing.T) {
	types := worldtest.NewTypes()
	base, left, right := gitStage(t, 1, 2, 3), gitStage(t, 4, 5, 3), gitStage(t, 7, 8, 9)
	prefix := "/entities/" + worldtest.ID(1).String() + "/components/unknown/"
	for i, name := range []string{"rooms/café.scene", "a.prefab"} {
		ours, theirs := left, right
		if i == 1 {
			ours, theirs = theirs, ours
		}
		raw, err := MarshalGitSidecar(types, name, base, ours, theirs)
		if err != nil {
			t.Fatal(err)
		}
		again, err := MarshalGitSidecar(types, name, base, ours, theirs)
		if err != nil || !bytes.Equal(raw, again) {
			t.Fatal("nondeterministic sidecar", err)
		}
		g, err := OpenGitConflict(types, name, ours, raw)
		if err != nil {
			t.Fatal(err)
		}
		choices := map[string]Side{}
		for j, field := range []string{"a~1b~0", "y"} {
			r, err := g.Resolve(ours, raw, choices)
			if err != nil || r.Data != nil || len(r.Conflicts) != 2-j {
				t.Fatalf("partial %+v %v", r, err)
			}
			row := r.Conflicts[0]
			if row.Path != prefix+field || string(row.Base) != strconv.Itoa(1+j) || string(row.Ours) != strconv.Itoa(4+3*i+j) || string(row.Theirs) != strconv.Itoa(7-3*i+j) {
				t.Fatalf("bad row %+v", row)
			}
			choices[row.Path] = []Side{Ours, Theirs}[j]
		}
		r, err := g.Resolve(ours, raw, choices)
		if err != nil || len(r.Conflicts) != 0 || !bytes.Equal(r.Data, gitStage(t, 4+3*i, 8-3*i, 9)) {
			t.Fatalf("lost clean edits or choices %v %s", err, r.Data)
		}
		for _, pair := range [][2][]byte{{left, append(bytes.Clone(raw), ' ')}, {append(bytes.Clone(ours), ' '), raw}} {
			if r, err := g.Resolve(pair[0], pair[1], choices); !errors.Is(err, ErrGitConflictChanged) || r.Data != nil {
				t.Fatalf("stale: %v %s", err, r.Data)
			}
		}
		choices[prefix+"y"] = "invalid"
		if r, err := g.Resolve(ours, raw, choices); err == nil || r.Data != nil {
			t.Fatal("invalid choice")
		}
	}
}

func TestGitSidecarValidation(t *testing.T) {
	const name = "a.scene"
	types := worldtest.NewTypes()
	base, ours, theirs := gitStage(t, 1, 2, 3), gitStage(t, 4, 5, 3), gitStage(t, 7, 8, 9)
	raw, err := MarshalGitSidecar(types, name, base, ours, theirs)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"", "/a.scene", "../a.scene", "dir/../a.scene", "./a.scene", "dir//a.scene", "a.scene\x00", `..\a.scene`, "C:/a.scene", "dir/.git/a.scene", "bad.material", "cafe\u0301.scene"} {
		if b, err := MarshalGitSidecar(types, s, base, ours, theirs); err == nil || b != nil {
			t.Fatalf("accepted path %q", s)
		}
	}
	reject := func(n string, o, side []byte) {
		t.Helper()
		if g, err := OpenGitConflict(types, n, o, side); err == nil || g != nil {
			t.Fatalf("accepted invalid pair %q %d", n, len(side))
		}
	}
	reject("b.scene", ours, raw)
	reject(name, theirs, raw)
	reject(name, ours, raw[:len(raw)-2])
	reject(name, ours, append(bytes.Clone(raw), '0'))
	reject(name, ours, make([]byte, MaxGitSidecarBytes+1))
	reject(name, make([]byte, MaxGitSceneBytes+1), raw)
	for _, change := range [][2]string{
		{`"version":1`, `"version":2`},
		{`"version":1`, `"version":1,"version":1`},
		{`"version":1`, `"version":1,"extra":null`},
		{`"y":8`, `"y":88`},
		{`"z":9`, `"z":99`}, // clean edit leaves conflict rows unchanged
		{`"z":9`, `"z":9,"z":9`},
		{`"reason":`, `"extra":null,"reason":`},
		{`"different values"`, `"forged"`},
		{`"sha256":"`, `"sha256":"0`},
	} {
		b := bytes.Replace(raw, []byte(change[0]), []byte(change[1]), 1)
		if bytes.Equal(raw, b) {
			t.Fatalf("mutation missed %q", change[0])
		}
		reject(name, ours, b)
	}
	var wire gitSidecarV1
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	var rows []gitRow
	if err := json.Unmarshal(wire.Conflicts, &rows); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]gitRow{rows[:1], {rows[0], rows[0]}, {rows[1], rows[0]}} {
		wire.Conflicts, err = json.Marshal(bad)
		if err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(wire)
		if err != nil {
			t.Fatal(err)
		}
		reject(name, ours, append(b, '\n'))
	}
	if _, err := OpenGitConflict(types, name, ours, []byte("<<<<<<< HEAD")); !errors.Is(err, ErrMarkers) {
		t.Fatal("marker", err)
	}
	if _, err := MarshalGitSidecar(types, name, base, ours, ours); err == nil {
		t.Fatal("sidecar on clean merge")
	}
	if _, err := MarshalGitSidecar(types, name, base, bytes.TrimSpace(ours), theirs); err == nil {
		t.Fatal("noncanonical ours")
	}
}

func TestGitSidecarFutureVersion(t *testing.T) {
	types := worldtest.NewTypes()
	const name = "a.scene"
	ours := gitStage(t, 1, 2, 3)
	future := []byte(fmt.Sprintf(`{"schema_version":%d,"future":true}`, world.SceneVersion+1))
	raw, err := MarshalGitSidecar(types, name, ours, ours, future)
	if err != nil {
		t.Fatal(err)
	}
	g, err := OpenGitConflict(types, name, ours, raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, choice := range []Side{Ours, Theirs} {
		r, err := g.Resolve(ours, raw, map[string]Side{"/": choice})
		if err != nil || r.Data != nil || len(r.Conflicts) != 1 || r.Conflicts[0].Path != "/" {
			t.Fatalf("future schema resolved: %+v %v", r, err)
		}
	}
}
