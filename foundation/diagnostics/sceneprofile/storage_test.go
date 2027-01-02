package sceneprofile

import (
	"reflect"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestStorageOverlapAndExclusive(t *testing.T) {
	// A references both ranges, B uses the tail, and C sees the first
	// range. Neither resource identity nor a 50/50 split gives the answer.
	buf := make([]byte, 151)
	h := uint64(reflect.TypeFor[assets.Blob]().Size())
	for _, swapped := range []bool{false, true} {
		a, b := ownedBlob(buf[:15:100]), ownedBlob(buf[80:100:151])
		b.item.Asset = "other"
		links := []*sharedPayload{a, a, b}
		if swapped {
			links = []*sharedPayload{b, a, b}
		}
		r := snapshotWith([]Object{{ComponentBytes: 3}, {ComponentBytes: 11}, {ComponentBytes: 25}}, links, []*sharedPayload{b}, []*sharedPayload{a})
		if r.SharedBytes != 2*h+151 || r.AssetBytes != r.SharedBytes || r.SceneRAM != r.SharedBytes+39 || r.ComponentBytes != 39 {
			t.Fatal(r)
		}
		for i, n := range []uint64{2*h + 151, h + 71, h + 100} {
			o := r.Objects[i]
			if o.SharedRAM != n || o.RAM != n+o.ComponentBytes || o.ExclusiveRAM != o.ComponentBytes || o.RAM != o.ExclusiveRAM+o.SharedRAM {
				t.Fatal(i, o)
			}
		}
		if len(r.Objects[0].Resources) != 2 || len(r.Assets) != 2 {
			t.Fatal(r)
		}
	}
	a, b := ownedBlob(buf[:30:100]), ownedBlob(buf[80:])
	b.item.Asset = "second"
	r := snapshotWith(make([]Object, 2), []*sharedPayload{a}, []*sharedPayload{b})
	if r.SharedBytes != 20 || r.Objects[0].ExclusiveRAM != h+80 || r.Objects[1].ExclusiveRAM != h+51 || r.SceneRAM != 2*h+151 {
		t.Fatal(r)
	}
}

func TestStorageNestedAndAliased(t *testing.T) {
	buf := make([]byte, 81)
	tex := &assets.Texture{Mips: [][]byte{buf[:32], buf[32:]}}
	p := assetPayload(tex)
	p.item.Asset = "texture"
	r := snapshotWith(make([]Object, 1), []*sharedPayload{p})
	want := uint64(81 + reflect.TypeFor[assets.Texture]().Size() + 2*reflect.TypeFor[[]byte]().Size())
	if r.SceneRAM != want || r.UploadBytes != 81 || r.Objects[0].ExclusiveRAM != want || r.SharedBytes != 0 {
		t.Fatal(r)
	}
	model := &assets.Model{Name: "flower", Animations: []assets.Animation{{Channels: []assets.Channel{{Keys: make([]assets.Keyframe, 1, 7)}}}}}
	model.Animations[0].Name = model.Name[2:]
	p = assetPayload(model)
	p.item.Asset = "model"
	r = snapshotWith(make([]Object, 1), []*sharedPayload{p})
	want = uint64(6 + reflect.TypeFor[assets.Model]().Size() + reflect.TypeFor[assets.Animation]().Size() + reflect.TypeFor[assets.Channel]().Size() + 7*reflect.TypeFor[assets.Keyframe]().Size())
	if r.AssetBytes != want || r.PartialAssets != 0 || r.Objects[0].RAM != want {
		t.Fatal(want, r)
	}
}

func TestStorageFlagsOpaqueData(t *testing.T) {
	p := assetPayload(&assets.Material{Surface: &gfx.SurfaceGraph{Outputs: map[string]int{"color": 1}}})
	p.item.Asset = "material"
	r := snapshotWith(make([]Object, 1), []*sharedPayload{p})
	if !r.Assets[0].Partial || r.PartialAssets != 1 || r.Objects[0].PartialAssets != 1 || r.SceneRAM == 0 {
		t.Fatal(r)
	}
}

func TestStorageCountsKnownBlocks(t *testing.T) {
	const block = 1 << 20
	parts := make([][]byte, 12)
	for i := range parts {
		parts[i] = make([]byte, block)
	}
	p := assetPayload(&assets.Texture{Mips: parts})
	p.item.Asset = "texture"
	var links [][]*sharedPayload
	for range 4 {
		links = append(links, []*sharedPayload{p})
	}
	s := snapshotWith(make([]Object, len(links)), links...)
	want := uint64(12*block + reflect.TypeFor[assets.Texture]().Size() + 12*reflect.TypeFor[[]byte]().Size())
	for _, o := range s.Objects {
		if o.RAM != want || o.SharedRAM != want || o.ExclusiveRAM != 0 || o.GPU != 12*block {
			t.Fatal(o)
		}
	}
	if s.SceneRAM != want || s.SharedBytes != want || s.UploadBytes != 12*block {
		t.Fatal(s)
	}
	t.Logf("source %d B, storage %d B once for %d owners", s.UploadBytes, s.SceneRAM, len(links))
}

func TestStorageArrayReferenceOrder(t *testing.T) {
	id := uuid.NewV4()
	arr, err := core.NewArray(core.KindUUID, []core.Value{core.UUIDValue(id)})
	if err != nil {
		t.Fatal(err)
	}
	for _, assetFirst := range []bool{true, false} {
		m := sceneMemory{files: make(map[assets.GUID]*sharedPayload), arrays: make(map[core.Array]*sharedPayload), links: make([][]*sharedPayload, 2)}
		m.value(0, core.ArrayValue(arr), assetFirst)
		m.value(0, core.ArrayValue(arr), !assetFirst)
		m.value(1, core.ArrayValue(arr), false)
		s := m.snapshot(make([]Object, 2))
		if s.SceneRAM != uint64(reflect.TypeFor[core.Value]().Size()) || s.SceneRAM != s.SharedBytes || s.MissingAssets != 1 || len(s.Assets) != 1 || s.Assets[0].Owners != 1 || s.Objects[1].MissingAssets != 0 {
			t.Fatal(assetFirst, s)
		}
	}
}

// Complete synthetic snapshots with the same streaming owner accounting.
func (m *sceneMemory) snapshot(objects []Object, components ...blockList) Snapshot {
	r := Snapshot{Objects: objects}
	seen := blockOwners{}
	for i, links := range m.links {
		var l blockList
		if i < len(components) {
			l = components[i]
		}
		seen.visitObject(&r, i, l, links)
	}
	return m.finish(r)
}
