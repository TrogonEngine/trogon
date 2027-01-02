package sceneprofile

import (
	"reflect"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// Build snapshots through the same owner links as a registry scan.
func ownedBlob(data []byte) *sharedPayload {
	p := assetPayload(&assets.Blob{Data: data})
	p.item.Asset = "texture"
	return p
}

func snapshotWith(objects []Object, resources ...[]*sharedPayload) Snapshot {
	m := sceneMemory{links: make([][]*sharedPayload, len(objects))}
	for i, links := range resources {
		for _, p := range links {
			m.link(i, p)
		}
	}
	return m.snapshot(objects)
}

func TestCompareSharesAndTurnover(t *testing.T) {
	one, two, gone, fresh := uuid.NewV4(), uuid.NewV4(), uuid.NewV4(), uuid.NewV4()
	payload := func(name string, n int) *sharedPayload {
		p := ownedBlob(make([]byte, n))
		p.item.Asset = name
		return p
	}
	header := uint64(reflect.TypeFor[assets.Blob]().Size())
	shared := header + 101
	s := snapshotWith([]Object{{ID: one, ComponentBytes: 10}, {ID: two, ComponentBytes: 10}, {ID: gone, ComponentBytes: 2}},
		[]*sharedPayload{payload("texture", 101)}, nil, []*sharedPayload{payload("gone", 50)})
	b := s.Baseline()
	s.Objects[0].RAM = 0
	s.Assets[0].RAM = 0
	tex := payload("texture", 101)
	now := snapshotWith([]Object{{ID: two, ComponentBytes: 10}, {ID: one, ComponentBytes: 10}, {ID: fresh, ComponentBytes: 2}},
		[]*sharedPayload{tex}, []*sharedPayload{tex}, []*sharedPayload{payload("new", 25)})
	for range 2 {
		diff := now.Compare(b)
		if diff != (Changes{PreviousRAM: 173 + 2*header, Added: 1, AddedRAM: 27 + header, Removed: 1, RemovedRAM: 52 + header, AssetChange: -25, SharedChange: int64(shared)}) {
			t.Fatal(diff)
		}
		x, y, z := now.Objects[0], now.Objects[1], now.Objects[2]
		if x.RAMChange != int64(shared) || x.ExclusiveChange != 0 || y.RAMChange != 0 || y.ExclusiveChange != -int64(shared) || y.Added || !z.Added || z.RAMChange != int64(27+header) {
			t.Fatal(now.Objects)
		}
		sum := diff.SharedChange - int64(diff.RemovedRAM)
		for _, o := range now.Objects {
			sum += o.ExclusiveChange
		}
		if sum != int64(now.SceneRAM)-int64(diff.PreviousRAM) {
			t.Fatal("scene delta", sum)
		}
		if a := now.Assets[0]; a.RAMChange != 0 || a.OwnerChange != 1 || a.RAM != shared {
			t.Fatal(a)
		}
	}
	SortAssets(now.Assets, "growth")
	if now.Assets[0].Asset != "new" || now.Assets[0].RAMChange != int64(25+header) {
		t.Fatal(now.Assets)
	}
}

func TestCompareMissingAssetsAndEmptyScenes(t *testing.T) {
	id := uuid.NewV4()
	loaded := snapshotWith([]Object{{ID: id}}, []*sharedPayload{ownedBlob(make([]byte, 90))})
	missing := snapshotWith([]Object{{ID: id}}, []*sharedPayload{{item: Resource{Asset: "texture", Missing: true}}})
	n := int64(90 + reflect.TypeFor[assets.Blob]().Size())
	c := loaded.Compare(missing.Baseline())
	if c.PreviousMissing != 1 || c.AssetChange != n || loaded.Objects[0].Added || loaded.Assets[0].OwnerChange != 0 {
		t.Fatal(c)
	}
	c = missing.Compare(loaded.Baseline())
	if c.AssetChange != -n || missing.Assets[0].RAMChange != -n || !missing.Assets[0].Missing || missing.Objects[0].MissingAssets != 1 {
		t.Fatal(c)
	}
	if c = (Snapshot{}).Compare(loaded.Baseline()); c.Removed != 1 || c.RemovedRAM != uint64(n) || c.AssetChange != -n {
		t.Fatal(c)
	}
	if c = missing.Compare(Baseline{}); c.Added != 1 || !missing.Objects[0].Added || missing.Objects[0].RAMChange != 0 {
		t.Fatal(c)
	}
}

func TestTransferWithSameOwnerCount(t *testing.T) {
	a, b := uuid.NewV4(), uuid.NewV4()
	build := func(index, n int) Snapshot {
		links := make([][]*sharedPayload, 2)
		links[index] = []*sharedPayload{ownedBlob(make([]byte, n))}
		return snapshotWith([]Object{{ID: a}, {ID: b}}, links...)
	}
	old := build(0, 91).Baseline()
	current := build(1, 91)
	c := current.Compare(old)
	size := int64(current.SceneRAM)
	if c.AssetChange != 0 || current.Assets[0].OwnerChange != 0 || current.Objects[0].ExclusiveChange != -size || current.Objects[1].ExclusiveChange != size {
		t.Fatal(current)
	}
	grown := build(1, 100)
	if c := grown.Compare(old); c.AssetChange != 9 || grown.Objects[1].RAMChange != size+9 {
		t.Fatal(grown)
	}
}
