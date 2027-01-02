// Package sceneprofile counts referenced data in a
// world store. Capture on the frame thread, outside deterministic systems.
package sceneprofile

import (
	"cmp"
	"encoding/json"
	"math/bits"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Component slots belong to one object. Interned values and resident assets
// can be referenced by several objects, even through different materials.
type Resource struct {
	// Changes are populated on full asset rows.
	RAMChange   int64  `json:"ram_change_bytes,omitempty"`
	OwnerChange int    `json:"owner_change,omitempty"`
	Name        string `json:"name"`
	RAM         uint64 `json:"ram_bytes"`
	GPU         uint64 `json:"gpu_upload_bytes"`
	Owners      int    `json:"owners"`
	Asset       string `json:"asset,omitempty"`
	Partial     bool   `json:"partial,omitempty"`
	Missing     bool   `json:"missing,omitempty"`
}

// Object includes the full union of data reachable by this subject.
// RAM = ExclusiveRAM + SharedRAM. Shared bytes also appear on other rows.
// These figures describe storage, not RSS or bytes freed on deletion.
type Object struct {
	Heap            HeapBlocks `json:"go_heap_blocks,omitzero"`
	Added           bool       `json:"added,omitempty"`
	ExclusiveChange int64      `json:"exclusive_change_bytes,omitempty"`
	ExclusiveRAM    uint64     `json:"exclusive_ram_bytes"`
	ComponentBytes  uint64     `json:"component_bytes"`
	MissingAssets   int        `json:"unloaded_assets,omitempty"`
	PartialAssets   int        `json:"partial_assets,omitempty"`
	RAMChange       int64      `json:"ram_change_bytes,omitempty"`
	ID              uuid.UUID  `json:"id"`
	Name            string     `json:"name"`
	RAM             uint64     `json:"ram_bytes"`
	SharedRAM       uint64     `json:"shared_ram_bytes"`
	GPU             uint64     `json:"gpu_upload_bytes"`
	Triangles       int        `json:"triangles"`
	ComponentCount  int        `json:"component_count"`
	Components      []Resource `json:"components,omitempty"`
	Resources       []Resource `json:"resources,omitempty"`
	LogicCost
}

type sharedPayload struct {
	blocks       blockList
	item         Resource
	triangles    int
	dependencies []assets.GUID
	owners       []int
	root         assets.Asset
	spans        []span
	alone        uint64
	last         int // one visit per object, including indirect references
}

type sceneMemory struct {
	registry assets.Registry
	files    map[assets.GUID]*sharedPayload
	texts    map[core.Text]*sharedPayload
	arrays   map[core.Array]*sharedPayload
	// Keep the owner counts until all objects have been visited.
	links [][]*sharedPayload
}

// Only built-in, immutable asset formats are traversed. Names, nested
// animation buffers and shared backing stores are included. For textures,
// count the actual source mip bytes even if a format would predict more.
func assetPayload(a assets.Asset) *sharedPayload {
	p := &sharedPayload{root: a}
	x := &p.item
	x.Name = a.Kind().String()
	switch v := a.(type) {
	case *assets.Mesh:
		x.Name += " · " + v.Name
		x.GPU = uint64(v.GPUBytes())
		p.triangles = v.IndexCount() / 3
		p.dependencies = v.Materials
	case *assets.Texture:
		x.Name += " · " + v.Name
		for _, mip := range v.Mips {
			x.GPU += uint64(len(mip))
		}
	case *assets.Material:
		x.Name += " · " + v.Name
		p.dependencies = v.Dependencies()
	case *assets.Model:
		x.Name += " · " + v.Name
		p.dependencies = v.Dependencies()
	case *assets.Shader:
		x.Name += " · " + v.Name
	case *assets.Blob, *assets.Scene:
	default:
		x.Partial = true
		return p
	}
	x.Name = strings.TrimSuffix(x.Name, " · ")
	p.trace(reflect.ValueOf(a))
	return p
}

func (m *sceneMemory) link(i int, p *sharedPayload) bool {
	if p.last == i+1 {
		return false
	}
	p.last = i + 1
	p.owners = append(p.owners, i)
	p.item.Owners++
	m.links[i] = append(m.links[i], p)
	return true
}

// Lookup and Get never request a load or acquire an asset reference.
func (m *sceneMemory) asset(i int, g assets.GUID) {
	if g.IsZero() {
		return
	}
	p := m.files[g]
	if p == nil {
		if m.registry != nil {
			if h, ok := m.registry.Lookup(g); ok {
				if a, ready := m.registry.Get(h); ready && a != nil {
					p = assetPayload(a)
				}
			}
		}
		if p == nil {
			p = &sharedPayload{item: Resource{Name: "Asset not loaded", Missing: true}}
		}
		p.item.Asset = g.String()
		m.files[g] = p
	}
	if m.link(i, p) {
		for _, dep := range p.dependencies {
			m.asset(i, dep)
		}
	}
}

func (m *sceneMemory) value(i int, v core.Value, asset bool) {
	switch v.Kind() {
	case core.KindUUID:
		if asset {
			m.asset(i, assets.GUID(v.UUID()))
		}
	case core.KindText:
		t := v.Text()
		p := m.texts[t]
		if p == nil {
			text := t.String()
			if text == "" {
				return
			}
			p = &sharedPayload{item: Resource{Name: "Text"}}
			p.trace(reflect.ValueOf(text))
			m.texts[t] = p
		}
		m.link(i, p)
	case core.KindArray:
		a := v.Array()
		n := a.Len()
		if n == 0 {
			return
		}
		p := m.arrays[a]
		if p == nil {
			p = &sharedPayload{item: Resource{Name: "Array", RAM: uint64(n) * uint64(reflect.TypeFor[core.Value]().Size())}}
			p.blocks.array(a)
			m.arrays[a] = p
		}
		// One interned UUID sequence can back both a plain data field
		// and an asset field. Its first use does not determine its role.
		first := m.link(i, p)
		if (first && a.Element() == core.KindText) || (asset && a.Element() == core.KindUUID) {
			for j := range n {
				m.value(i, a.At(j), asset)
			}
		}
	}
}

// Subject identifies an object or a generated mesh with no store entity.
type Subject struct {
	ID   uuid.UUID
	Name string
	Mesh gfx.MeshInstance
}

// Subjects includes non-spatial entities such as procedural graphs and scripts.
func Subjects(st world.Store) []Subject {
	nodes := make([]Subject, 0, st.Len())
	for i := range st.Len() {
		h := st.At(i)
		n := Subject{ID: st.ID(h)}
		if name, ok := st.Get(h, world.NameComponentID).(*world.Name); ok {
			n.Name = name.Text.String()
		}
		if n.Name == "" {
			n.Name = n.ID.String()[28:]
		}
		if mesh, ok := st.Get(h, gfx.MeshInstanceComponentID).(*gfx.MeshInstance); ok {
			n.Mesh = *mesh
		}
		nodes = append(nodes, n)
	}
	return nodes
}

// Capture snapshots all scene objects. Pass nil for reg without a resident registry.
func Capture(st world.Store, reg assets.Registry) Snapshot {
	return Measure(st, Subjects(st), reg)
}

// Measure counts distinct data across the supplied objects. It never
// loads missing assets or retains pointers into the world.
func Measure(st world.Store, nodes []Subject, reg assets.Registry) Snapshot {
	m := sceneMemory{registry: reg, files: make(map[assets.GUID]*sharedPayload), texts: make(map[core.Text]*sharedPayload), arrays: make(map[core.Array]*sharedPayload), links: make([][]*sharedPayload, len(nodes))}
	report := Snapshot{Objects: make([]Object, len(nodes))}
	seen := blockOwners{}
	var blocks blockList
	types := st.Types()
	lister, _ := st.(world.Lister)
	count := 0
	if lister != nil && types.Len() <= world.MaxTypeSet {
		count = st.Len()
	}
	resolver, _ := st.(world.Resolver)
	type column struct {
		acc  world.Accessor
		last blockCache
	}
	cols := make([]column, types.Len())
	if resolver != nil {
		for j := range cols {
			cols[j].acc = resolver.Resolve(types.At(j).ID())
		}
	}
	for i, n := range nodes {
		obj := &report.Objects[i]
		obj.ID, obj.Name = n.ID, n.Name
		blocks.reset()
		// Both Capture and the editor typically use the store order. For
		// custom lists, only trust a type mask on an exact ID match.
		var entity world.Entity
		var mask world.TypeSet
		indexed := false
		if i < count {
			var id uuid.UUID
			entity, id, mask = lister.List(i)
			indexed = id == n.ID
		}
		found := indexed
		if !found {
			entity, found = st.Lookup(n.ID)
		}
		if found {
			if indexed {
				nc := 0
				for _, word := range mask {
					nc += bits.OnesCount64(word)
				}
				if nc > 0 {
					obj.Components = make([]Resource, 0, nc)
				}
			}
			for j := 0; j < types.Len(); j++ {
				if indexed {
					// Jump over unoccupied types while keeping schema order.
					rest := mask[j>>6] >> (j & 63)
					if rest == 0 {
						j |= 63
						continue
					}
					j += bits.TrailingZeros64(rest)
				}
				t := types.At(j)
				col := &cols[j]
				var ptr any
				if col.acc != nil {
					ptr = col.acc.Get(entity)
				} else {
					ptr = st.Get(entity, t.ID())
				}
				if ptr == nil {
					continue
				}
				size := uint64(t.GoType().Size())
				obj.ComponentBytes += size
				if size > 0 {
					blocks.component(ptr, &col.last)
				}
				obj.Components = append(obj.Components, Resource{Name: t.Name(), RAM: size, Owners: 1})
				for _, f := range t.Schema().Fields {
					asset := strings.HasPrefix(f.Reference, "asset:")
					if f.Kind != core.KindText && f.Kind != core.KindArray && !asset {
						continue
					}
					if v, ok := t.GetField(ptr, f.ID); ok {
						m.value(i, v, asset)
					}
				}
			}
		}
		obj.ComponentCount = len(obj.Components)
		// Graph previews can have a mesh without an authored ECS entity.
		m.asset(i, assets.GUID(n.Mesh.Mesh))
		m.asset(i, assets.GUID(n.Mesh.Material))
		seen.visitObject(&report, i, blocks, m.links[i])
	}
	report = m.finish(report)
	runtime.KeepAlive(st)
	return report
}

// HeapBlocks describes whole live Go allocator slots reached via the scene
// scan. Component, shared and possibly packed bytes are overlapping subsets of Bytes.
// A single reference is not evidence of exclusive ownership or reclaimability.
type HeapBlocks struct {
	Count          int    `json:"block_count"`
	Bytes          uint64 `json:"block_bytes"`
	ComponentBytes uint64 `json:"component_block_bytes"`
	SharedBytes    uint64 `json:"shared_block_bytes"`
	MayPackBytes   uint64 `json:"possibly_packed_bytes"`
	UnresolvedRefs int    `json:"unresolved_refs"`
}

// Storage separates the scene union into non-additive views. Shared bytes
// may also belong to assets. Component slots are always object-local.
type Storage struct {
	SceneMB        json.Number `json:"scene_ram_mb"`
	SharedMB       json.Number `json:"scene_shared_ram_mb"`
	ComponentMB    json.Number `json:"scene_component_mb"`
	AssetMB        json.Number `json:"scene_asset_mb"`
	UploadMB       json.Number `json:"gpu_upload_mb"`
	Heap           HeapBlocks  `json:"go_heap_blocks,omitzero"`
	ComponentBytes uint64      `json:"scene_component_bytes"`
	AssetBytes     uint64      `json:"scene_asset_bytes"`
	SharedBytes    uint64      `json:"scene_shared_ram_bytes"`
	PartialAssets  int         `json:"partial_assets"`
}

// Snapshot accounts for every referenced asset once in the totals.
type Snapshot struct {
	Storage
	Objects       []Object   `json:"objects"`
	Assets        []Resource `json:"assets"`
	SceneRAM      uint64     `json:"scene_ram_bytes"`
	UploadBytes   uint64     `json:"gpu_upload_bytes"`
	Triangles     int        `json:"triangles"`
	MissingAssets int        `json:"unloaded_assets"`
}

// SortAssets orders resources by name, GPU upload, owners or RAM.
func SortAssets(items []Resource, key string) {
	slices.SortFunc(items, func(a, b Resource) int {
		var d int
		switch key {
		case "growth":
			d = cmp.Compare(b.RAMChange, a.RAMChange)
		case "name":
			d = cmp.Compare(a.Name, b.Name)
		case "gpu":
			d = cmp.Compare(b.GPU, a.GPU)
		case "owners":
			d = cmp.Compare(b.Owners, a.Owners)
		}
		return cmp.Or(d, cmp.Compare(b.RAM, a.RAM), cmp.Compare(a.Name, b.Name), cmp.Compare(a.Asset, b.Asset))
	})
}

// Compare orders objects by a selected metric and breaks ties by name and ID.
func Compare(a, b *Object, key string, ascending bool) int {
	var d int
	switch key {
	case "blocks":
		d = cmp.Compare(a.Heap.Bytes, b.Heap.Bytes)
	case "exclusive":
		d = cmp.Compare(a.ExclusiveRAM, b.ExclusiveRAM)
	case "shared":
		d = cmp.Compare(a.SharedRAM, b.SharedRAM)
	case "growth":
		d = cmp.Compare(a.RAMChange, b.RAMChange)
	case "name":
		d = cmp.Compare(a.Name, b.Name)
	case "gpu":
		d = cmp.Compare(a.GPU, b.GPU)
	case "triangles":
		d = cmp.Compare(a.Triangles, b.Triangles)
	case "logic":
		d = cmp.Compare(a.LogicNS+a.ScriptNS, b.LogicNS+b.ScriptNS)
	case "allocated":
		d = cmp.Compare(a.HandlerAllocBytes, b.HandlerAllocBytes)
	case "components":
		d = cmp.Compare(a.ComponentCount, b.ComponentCount)
	default:
		d = cmp.Compare(a.RAM, b.RAM)
	}
	if !ascending {
		d = -d
	}
	return cmp.Or(d, cmp.Compare(a.Name, b.Name), a.ID.Compare(b.ID))
}

// SearchText includes indirect references so an asset ID finds every user.
func (o *Object) SearchText() string {
	var b strings.Builder
	b.WriteString(o.Name + " " + o.ID.String())
	for _, c := range o.Components {
		b.WriteString(" " + c.Name)
	}
	for _, a := range o.Resources {
		b.WriteString(" " + a.Name + " " + a.Asset)
	}
	return b.String()
}
