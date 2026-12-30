package sceneprofile

import "uuid"

// Baseline holds counts, never the addresses, world or resident data.
type Baseline struct {
	objects               map[uuid.UUID]objectSize
	assets                map[string]assetSize
	ram, shared, assetRAM uint64
	missing, partial      int
}
type objectSize struct{ ram, exclusive uint64 }
type assetSize struct {
	ram    uint64
	owners int
}

// Baseline records the full scene before any filtering or pagination.
func (s Snapshot) Baseline() Baseline {
	b := Baseline{
		objects: make(map[uuid.UUID]objectSize, len(s.Objects)), assets: make(map[string]assetSize, len(s.Assets)),
		ram: s.SceneRAM, shared: s.SharedBytes, assetRAM: s.AssetBytes, missing: s.MissingAssets, partial: s.PartialAssets,
	}
	for i := range s.Objects {
		o := &s.Objects[i]
		b.objects[o.ID] = objectSize{o.RAM, o.ExclusiveRAM}
	}
	for _, a := range s.Assets {
		b.assets[a.Asset] = assetSize{a.RAM, a.Owners}
	}
	return b
}

// Changes reconciles the scene delta with all current ExclusiveChange
// values minus RemovedRAM plus SharedChange. Object reference totals can
// overlap. AssetChange is a separate view of the same data.
type Changes struct {
	PreviousRAM     uint64 `json:"previous_ram_bytes"`
	PreviousMissing int    `json:"previous_unloaded_assets"`
	PreviousPartial int    `json:"previous_partial_assets"`
	Added           int    `json:"added_objects"`
	AddedRAM        uint64 `json:"added_exclusive_bytes"`
	Removed         int    `json:"removed_objects"`
	RemovedRAM      uint64 `json:"removed_exclusive_bytes"`
	SharedChange    int64  `json:"shared_change_bytes"`
	AssetChange     int64  `json:"asset_ram_change_bytes"`
}

// Compare annotates the current complete snapshot by ID, even when row
// order and owner counts have changed. No prior snapshot is mutated.
func (s Snapshot) Compare(b Baseline) Changes {
	c := Changes{
		PreviousRAM: b.ram, PreviousMissing: b.missing, PreviousPartial: b.partial,
		Removed: len(b.objects), RemovedRAM: b.ram - b.shared,
		AssetChange:  int64(s.AssetBytes) - int64(b.assetRAM),
		SharedChange: int64(s.SharedBytes) - int64(b.shared),
	}
	for i := range s.Assets {
		a := &s.Assets[i]
		old := b.assets[a.Asset]
		a.RAMChange = int64(a.RAM) - int64(old.ram)
		a.OwnerChange = a.Owners - old.owners
	}
	for i := range s.Objects {
		o := &s.Objects[i]
		old, found := b.objects[o.ID]
		o.Added = !found
		o.RAMChange = int64(o.RAM) - int64(old.ram)
		o.ExclusiveChange = int64(o.ExclusiveRAM) - int64(old.exclusive)
		if found {
			c.Removed--
			c.RemovedRAM -= old.exclusive
		} else {
			c.Added++
			c.AddedRAM += o.ExclusiveRAM
		}
	}
	return c
}
