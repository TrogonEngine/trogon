package runtimeplay

import (
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/diagnostics/sceneprofile"
)

func TestProfileBaseline(t *testing.T) {
	var b ProfileBaseline
	a, z := uuid.NewV4(), uuid.NewV4()
	read := func(tick uint64, q agent.PlayProfileParams) (ProfileResult, error) {
		stone := sceneprofile.Resource{Name: "large", Asset: "stone", RAM: 700 - tick, Owners: 1}
		sand := sceneprofile.Resource{Name: "small", Asset: "sand", RAM: 2 * tick, Owners: 1}
		report := sceneprofile.Snapshot{SceneRAM: 1010 + tick, Storage: sceneprofile.Storage{AssetBytes: 700 + tick}, Assets: []sceneprofile.Resource{stone, sand}, Objects: []sceneprofile.Object{
			{ID: a, Name: "first", RAM: 1000 - tick, ExclusiveRAM: 1000 - tick, Resources: []sceneprofile.Resource{stone}},
			{ID: z, Name: "last", RAM: 10 + 2*tick, ExclusiveRAM: 10 + 2*tick, Resources: []sceneprofile.Resource{sand}},
		}}
		return b.RankProfile("cave", "shared_play", tick, report, q, func(q, s string) bool { return strings.Contains(s, q) })
	}
	pin := agent.PlayProfileParams{BaselineID: "capture", GroupBy: "asset", Query: "large", Limit: 1}
	first, err := read(0, pin)
	if err != nil || first.BaselineID == "" || first.BaselineTick == nil || *first.BaselineTick != 0 || first.Matches != 1 || first.Changes != nil {
		t.Fatal(first, err)
	}
	if _, err := read(1, agent.PlayProfileParams{BaselineID: "capture", Object: "absent"}); err == nil {
		t.Fatal("captured invalid query")
	}
	q := agent.PlayProfileParams{BaselineID: first.BaselineID, Sort: "growth", Limit: 1}
	page, err := read(3, q)
	if err != nil || page.Changes == nil || page.Changes.AssetChange != 3 || page.Change == nil || *page.Change != 3 || page.Matches != 2 || page.Next != 1 || page.Objects[0].ID != z || page.Objects[0].RAMChange != 6 || page.Objects[0].Added {
		t.Fatal(page, err)
	}
	q.Offset = 1
	next, err := read(3, q)
	if err != nil || next.Objects[0].ID != a || next.Objects[0].RAMChange != -3 || *next.Changes != *page.Changes {
		t.Fatal(next, err)
	}
	q.Offset, q.GroupBy = 0, "asset"
	assets, err := read(5, q)
	if err != nil || assets.Assets[0].Asset != "sand" || assets.Assets[0].RAMChange != 10 {
		t.Fatal(assets, err)
	}
	again, err := read(6, pin)
	if err != nil || again.BaselineID == first.BaselineID || *first.BaselineTick != 0 {
		t.Fatal(again, err)
	}
	if _, err := read(7, q); err == nil {
		t.Fatal("compared against a replaced baseline")
	}
	q.BaselineID = again.BaselineID
	if _, err := read(2, q); err == nil {
		t.Fatal("compared against a future sample")
	}
	if _, err := b.RankProfile("other", "shared_play", 7, sceneprofile.Snapshot{}, q, nil); err == nil {
		t.Fatal("compared across scenes")
	}
	for _, bad := range []agent.PlayProfileParams{{Sort: "growth"}, {Sort: "growth", BaselineID: "capture"}, {BaselineID: "capture", Baseline: 1}, {BaselineID: "capture", SampleTicks: 1}, {BaselineID: "invalid"}} {
		if CheckProfile(bad) == nil {
			t.Fatal(bad)
		}
	}
}
