package sceneprofile

import (
	"testing"
	"uuid"
)

func TestCompareSharesAndTurnover(t *testing.T) {
	one, two, gone, fresh := uuid.NewV4(), uuid.NewV4(), uuid.NewV4(), uuid.NewV4()
	s := Summarize([]Object{
		{ID: one, Name: "A", RAM: 111, Resources: []Resource{{Asset: "texture", RAM: 101, Owners: 1}}},
		{ID: two, Name: "B", RAM: 10},
		{ID: gone, Name: "C", RAM: 52, Resources: []Resource{{Asset: "gone", RAM: 50, Owners: 1}}},
	})
	b := s.Baseline()
	s.Objects[0].RAM = 0
	s.Assets[0].RAM = 0
	now := Summarize([]Object{
		{ID: two, Name: "A", RAM: 60, SharedRAM: 50, Resources: []Resource{{Asset: "texture", RAM: 50, Owners: 2}}},
		{ID: one, Name: "B", RAM: 61, SharedRAM: 51, Resources: []Resource{{Asset: "texture", RAM: 51, Owners: 2}}},
		{ID: fresh, Name: "C", RAM: 27, Resources: []Resource{{Asset: "new", RAM: 25, Owners: 1}}},
	})
	for range 2 {
		diff := now.Compare(b)
		if diff != (Changes{PreviousRAM: 173, Added: 1, AddedRAM: 27, Removed: 1, RemovedRAM: 52, AssetChange: -25}) {
			t.Fatal(diff)
		}
		if x, y, z := now.Objects[0], now.Objects[1], now.Objects[2]; x.RAMChange != 50 || x.Redistributed != 50 || y.RAMChange != -50 || y.Redistributed != -50 || y.Added || !z.Added || z.RAMChange != 27 {
			t.Fatal(now.Objects)
		}
		sum := -int64(diff.RemovedRAM)
		for _, o := range now.Objects {
			sum += o.RAMChange
		}
		if sum != int64(now.SceneRAM)-int64(diff.PreviousRAM) {
			t.Fatal("double-counted a share", sum)
		}
		if a := now.Assets[0]; a.RAMChange != 0 || a.OwnerChange != 1 || a.RAM != 101 {
			t.Fatal("ownership change increased the asset size", a)
		}
	}
	SortAssets(now.Assets, "growth")
	if now.Assets[0].Asset != "new" || now.Assets[0].RAMChange != 25 {
		t.Fatal(now.Assets)
	}
}

func TestCompareMissingAssetsAndEmptyScenes(t *testing.T) {
	id := uuid.NewV4()
	loaded := Summarize([]Object{{ID: id, RAM: 90, Resources: []Resource{{Asset: "a", Owners: 1, RAM: 90}}}})
	missing := Summarize([]Object{{ID: id, Resources: []Resource{{Asset: "a", Owners: 1, Missing: true}}}})
	c := loaded.Compare(missing.Baseline())
	if c.PreviousMissing != 1 || c.AssetChange != 90 || loaded.Objects[0].Added || loaded.Assets[0].OwnerChange != 0 {
		t.Fatal(c)
	}
	c = missing.Compare(loaded.Baseline())
	if c.AssetChange != -90 || missing.Assets[0].RAMChange != -90 || !missing.Assets[0].Missing {
		t.Fatal(c)
	}
	if c = (Snapshot{}).Compare(loaded.Baseline()); c.Removed != 1 || c.RemovedRAM != 90 || c.AssetChange != -90 {
		t.Fatal(c)
	}
	if c = missing.Compare(Baseline{}); c.Added != 1 || !missing.Objects[0].Added || missing.Objects[0].RAMChange != 0 {
		t.Fatal(c)
	}
}

func TestRedistributionWithSameOwnerCount(t *testing.T) {
	a, b := uuid.NewV4(), uuid.NewV4()
	build := func(id uuid.UUID, ram uint64) Snapshot {
		o := []Object{{ID: a}, {ID: b}}
		for i := range o {
			if o[i].ID == id {
				o[i].RAM = ram
				o[i].Resources = []Resource{{Asset: "texture", RAM: ram, Owners: 1}}
			}
		}
		return Summarize(o)
	}
	old := build(a, 91).Baseline()
	current := build(b, 91)
	c := current.Compare(old)
	if c.AssetChange != 0 || current.Assets[0].OwnerChange != 0 || current.Objects[0].Redistributed != -91 || current.Objects[1].Redistributed != 91 {
		t.Fatal(current)
	}
	grown := build(b, 100)
	if c := grown.Compare(old); c.AssetChange != 9 || grown.Objects[0].Redistributed != 0 || grown.Objects[1].Redistributed != 0 {
		t.Fatal("size changes must not be reported as pure redistribution", grown)
	}
}
