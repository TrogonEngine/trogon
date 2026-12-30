package sceneprofile

import "uuid"

// Baseline retains only sizes and ownership counts. It never pins a world,
// component, resident asset or previous report.
type Baseline struct {
	objects       map[uuid.UUID]objectSize
	assets        map[string]assetSize
	ram, assetRAM uint64
	missing       int
}

type objectSize struct {
	ram    uint64
	shares []assetShare
}

type assetShare struct {
	id  string
	ram uint64
}

type assetSize struct {
	ram    uint64
	owners int
}

// Baseline records the full scene before any filtering or pagination.
func (s Snapshot) Baseline() Baseline {
	b := Baseline{
		objects: make(map[uuid.UUID]objectSize, len(s.Objects)),
		assets:  make(map[string]assetSize, len(s.Assets)),
		ram:     s.SceneRAM, missing: s.MissingAssets,
	}
	links := 0
	for _, a := range s.Assets {
		links += a.Owners
	}
	shares := make([]assetShare, 0, links)
	for i := range s.Objects {
		o := &s.Objects[i]
		start := len(shares)
		for _, r := range o.Resources {
			if r.Asset != "" && r.RAM > 0 {
				shares = append(shares, assetShare{r.Asset, r.RAM})
			}
		}
		b.objects[o.ID] = objectSize{o.RAM, shares[start:len(shares):len(shares)]}
	}
	for _, a := range s.Assets {
		b.assets[a.Asset] = assetSize{a.RAM, a.Owners}
		b.assetRAM += a.RAM
	}
	return b
}

// Changes accounts for objects no longer present alongside the current
// rows. AssetChange is already included in the scene delta. A transfer
// between owners alone cannot increase the full asset estimate.
type Changes struct {
	PreviousRAM     uint64 `json:"previous_ram_bytes"`
	PreviousMissing int    `json:"previous_unloaded_assets"`
	Added           int    `json:"added_objects"`
	AddedRAM        uint64 `json:"added_ram_bytes"`
	Removed         int    `json:"removed_objects"`
	RemovedRAM      uint64 `json:"removed_ram_bytes"`
	AssetChange     int64  `json:"asset_ram_change_bytes"`
}

// Compare annotates the current complete snapshot in place, matching IDs
// even when names, row order and owner counts have changed. Removed rows
// contribute their old size only to the summary. No old scene is mutated.
func (s Snapshot) Compare(b Baseline) Changes {
	c := Changes{
		PreviousRAM: b.ram, PreviousMissing: b.missing,
		Removed: len(b.objects), RemovedRAM: b.ram,
		AssetChange: -int64(b.assetRAM),
	}
	// The number of owners can stay the same while their identities
	// change. Compare exact shares, including odd-byte remainders.
	stable := make(map[string]bool, len(s.Assets))
	for i := range s.Assets {
		a := &s.Assets[i]
		old := b.assets[a.Asset]
		a.RAMChange = int64(a.RAM) - int64(old.ram)
		a.OwnerChange = a.Owners - old.owners
		c.AssetChange += int64(a.RAM)
		if a.RAMChange == 0 && a.RAM > 0 {
			stable[a.Asset] = true
		}
	}
	for i := range s.Objects {
		o := &s.Objects[i]
		old, found := b.objects[o.ID]
		o.Added = !found
		o.RAMChange = int64(o.RAM) - int64(old.ram)
		o.Redistributed = 0
		for _, part := range old.shares {
			if stable[part.id] {
				o.Redistributed -= int64(part.ram)
			}
		}
		for _, part := range o.Resources {
			if stable[part.Asset] {
				o.Redistributed += int64(part.RAM)
			}
		}
		if found {
			c.Removed--
			c.RemovedRAM -= old.ram
		} else {
			c.Added++
			c.AddedRAM += o.RAM
		}
	}
	return c
}
