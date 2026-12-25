package worlds

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/procedural"
)

func TestWorldEdits(t *testing.T) {
	ctx := t.Context()
	g := roads(t, DefaultRoadConfig())
	before, err := g.Generate(ctx, 42, 1)
	if err != nil {
		t.Fatal(err)
	}
	revision := before.Revision()
	site := procedural.Cell{X: -30, Z: 17}
	to := procedural.Cell{X: 35, Z: -55}
	extra := procedural.Cell{X: 36, Z: -55}
	edits := Edits{
		{ID: LandmarkID("landmark/0"), Action: Move, At: site, Revision: revision},
		{ID: before.PropID(0), Action: Delete, Revision: revision},
		{ID: before.PropID(1), Action: Move, At: to, Revision: revision},
		{ID: ExtraID("grove"), Action: Add, At: extra, Asset: "tree", Yaw: 90, Revision: revision},
	}
	saved, err := edits.Encode()
	if err != nil {
		t.Fatal(err)
	}
	first, err := g.GenerateEdited(ctx, 42, 1, edits)
	if err != nil || len(first.Conflicts()) > 0 {
		t.Fatal(err, first.Conflicts())
	}
	if first.Revision() != revision || first.Landmarks[1].Cell != site || before.Landmarks[1].Cell == site || !first.Road(site) || slices.Equal(first.Stamps(), before.Stamps()) {
		t.Fatal("stale landmark or road")
	}
	for _, l := range first.Landmarks[1:] {
		if len(first.Route(first.Landmarks[0].Cell, l.Cell)) == 0 {
			t.Fatal("disconnected", l)
		}
	}
	seen := map[string]procedural.Instance{}
	cells := map[procedural.Cell]bool{}
	for i, p := range first.Props {
		id := first.PropID(i)
		c := procedural.Cell{X: p.X, Z: p.Z}
		h, _, ok := first.Ground(c)
		if _, dup := seen[id]; dup || cells[c] || !ok || h != p.Y || first.Reserved(c) {
			t.Fatal(id, c, p)
		}
		seen[id], cells[c] = p, true
	}
	moved, added := seen[edits[2].ID], seen[edits[3].ID]
	if _, ok := seen[edits[1].ID]; ok || moved.X != to.X || moved.Z != to.Z || moved.Yaw != before.Props[1].Yaw || added.X != extra.X || added.Z != extra.Z || added.Yaw != 90 {
		t.Fatal("wrong projections", moved, added)
	}
	slot := filepath.Join(t.TempDir(), "edits.json")
	if err := os.WriteFile(slot, saved, 0600); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(slot)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := DecodeEdits(data)
	if err != nil {
		t.Fatal(err)
	}
	slices.Reverse(reopened)
	again, err := reopened.Encode()
	if err != nil || !bytes.Equal(again, saved) {
		t.Fatal("noncanonical layer", err)
	}
	second, err := roads(t, DefaultRoadConfig()).GenerateEdited(ctx, 42, 8, reopened)
	if err != nil || !reflect.DeepEqual(first, second) {
		t.Fatal("changed after restart", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if n, err := g.GenerateEdited(cancelled, 42, 2, reopened); n != nil || !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled", err)
	}
	t.Logf("base %s, landmark %v -> %v, %d props, replayed with 8 workers", revision, before.Landmarks[1].Cell, site, len(first.Props))
}

func TestWorldEditConflicts(t *testing.T) {
	cfg := DefaultRoadConfig()
	g := roads(t, cfg)
	n, err := g.Generate(t.Context(), 42, 1)
	if err != nil {
		t.Fatal(err)
	}
	rev := n.Revision()
	edits := Edits{
		{ID: n.PropID(0), Action: Delete, Revision: rev},
		{ID: LandmarkID("landmark/4"), Action: Move, At: n.Landmarks[5].Cell, Revision: rev},
		{ID: ExtraID("rock"), Action: Add, At: procedural.Cell{X: 35, Z: -55}, Asset: "rock", Revision: rev},
	}
	original := slices.Clone(edits)
	cfg.PropSpacing = 0
	cfg.Landmarks = 4
	changed, err := roads(t, cfg).GenerateEdited(t.Context(), 42, 4, edits)
	if err != nil {
		t.Fatal(err)
	}
	conflicts := changed.Conflicts()
	if len(conflicts) != 2 || conflicts[0].Edit != edits[0] || conflicts[1].Edit != edits[1] || conflicts[0].Reason != "missing prop" || conflicts[1].Reason != "missing landmark" {
		t.Fatal(conflicts)
	}
	if conflicts[0].CurrentRevision != changed.Revision() || changed.Revision() == rev || len(changed.Props) != 1 || changed.PropID(0) != edits[2].ID {
		t.Fatal("lost revision or surviving addition", conflicts)
	}
	t.Logf("conflicts: %+v", conflicts)
	clear(conflicts)
	if !slices.Equal(original, edits) || changed.Conflicts()[0].Edit != edits[0] {
		t.Fatal("lost conflict or mutated layer")
	}
	repaired, err := g.GenerateEdited(t.Context(), 42, 1, edits)
	if err != nil || len(repaired.Conflicts()) != 0 || slices.Contains(repaired.Props, n.Props[0]) {
		t.Fatal("did not retry deletion", err)
	}
	blocked := Edits{
		{ID: ExtraID("a"), Action: Add, At: n.Landmarks[0].Cell, Asset: "sign", Revision: rev},
		{ID: ExtraID("b"), Action: Add, At: procedural.Cell{X: 10000}, Asset: "gate", Revision: rev},
		{ID: LandmarkID("landmark/0"), Action: Move, At: procedural.Cell{Z: -9999}, Revision: rev},
		{ID: n.PropID(0), Action: Move, At: procedural.Cell{X: n.Props[1].X, Z: n.Props[1].Z}, Revision: rev},
	}
	out, err := g.GenerateEdited(t.Context(), 42, 1, blocked)
	if err != nil || len(out.Conflicts()) != 4 || !slices.Equal(n.Landmarks, out.Landmarks) || !slices.Equal(n.Props, out.Props) {
		t.Fatal("rejected changes mutated network", err)
	}
}

func TestWorldEditValidation(t *testing.T) {
	e := Edit{ID: ExtraID("a"), Action: Add, Revision: strings.Repeat("a", 64), Asset: "flag"}
	b, err := (Edits{e}).Encode()
	if err != nil {
		t.Fatal(err)
	}
	if got, err := DecodeEdits(b); err != nil || !slices.Equal(got, Edits{e}) {
		t.Fatal("origin", got, err)
	}
	if _, err := (Edits{e, e}).Encode(); err == nil {
		t.Fatal("duplicate ID")
	}
	for _, bad := range []string{"null", "[{}]", strings.Replace(string(b), `"X":0,`, "", 1), strings.Replace(string(b), `"asset":`, `"asset":"x","asset":`, 1), strings.Replace(string(b), "extra:", "bad:", 1), strings.Replace(string(b), e.Revision, "a", 1), strings.Replace(string(b), `"action"`, `"unexpected"`, 1)} {
		if _, err := DecodeEdits([]byte(bad)); err == nil {
			t.Fatal("accepted", bad)
		}
	}
}

// Rerouting can remove a real source even without a seed or settings change.
func TestRoadEditRemovesSource(t *testing.T) {
	g := roads(t, DefaultRoadConfig())
	n, err := g.Generate(t.Context(), 42, 1)
	if err != nil {
		t.Fatal(err)
	}
	site := Edit{ID: LandmarkID("landmark/0"), Action: Move, At: procedural.Cell{X: -30, Z: 17}, Revision: n.Revision()}
	after, err := g.GenerateEdited(t.Context(), 42, 1, Edits{site})
	if err != nil {
		t.Fatal(err)
	}
	for i, p := range n.Props {
		c := procedural.Cell{X: p.X, Z: p.Z}
		if !after.Reserved(c) {
			continue
		}
		remove := Edit{ID: n.PropID(i), Action: Delete, Revision: site.Revision}
		layer := Edits{remove, site}
		changed, err := g.GenerateEdited(t.Context(), 42, 4, layer)
		if err != nil {
			t.Fatal(err)
		}
		conflicts := changed.Conflicts()
		if len(conflicts) != 1 || conflicts[0].Edit != remove || conflicts[0].Reason != "missing prop" || !changed.Reserved(c) {
			t.Fatal(conflicts)
		}
		undo, err := g.GenerateEdited(t.Context(), 42, 1, layer[:1])
		if err != nil || len(undo.Conflicts()) != 0 || slices.Contains(undo.Props, p) || len(undo.Props) != len(n.Props)-1 {
			t.Fatal("lost exclusion on undo", err)
		}
		t.Logf("reroute removed %s and undo restored its pending exclusion", remove.ID)
		return
	}
	t.Fatal("fixture did not remove a source")
}
