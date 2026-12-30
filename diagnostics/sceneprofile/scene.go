// Package sceneprofile estimates object and resident asset costs from a
// world store. Capture on the frame thread, outside deterministic systems.
package sceneprofile

import (
	"cmp"
	"reflect"
	"slices"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/world"
)

// Component slots belong to one object. Interned values and resident assets
// can be referenced by several objects, even through different materials.
type Resource struct {
	// Changes are populated on full assets, never on individual shares.
	RAMChange   int64  `json:"ram_change_bytes,omitempty"`
	OwnerChange int    `json:"owner_change,omitempty"`
	Name        string `json:"name"`
	RAM         uint64 `json:"ram_bytes"`
	GPU         uint64 `json:"gpu_upload_bytes"`
	Owners      int    `json:"owners"`
	Asset       string `json:"asset,omitempty"`
	Missing     bool   `json:"missing,omitempty"`
}

// Object records one object and its shares of resident resources.
type Object struct {
	Added bool `json:"added,omitempty"`
	// Redistributed is the part of RAMChange due to assets whose full size stayed constant.
	Redistributed  int64      `json:"redistributed_ram_bytes,omitempty"`
	RAMChange      int64      `json:"ram_change_bytes,omitempty"`
	ID             uuid.UUID  `json:"id"`
	Name           string     `json:"name"`
	RAM            uint64     `json:"ram_bytes"`
	SharedRAM      uint64     `json:"shared_ram_bytes"`
	GPU            uint64     `json:"gpu_upload_bytes"`
	Triangles      int        `json:"triangles"`
	ComponentCount int        `json:"component_count"`
	Components     []Resource `json:"components,omitempty"`
	Resources      []Resource `json:"resources,omitempty"`
	LogicNS        int64      `json:"logic_ns,omitempty"`
	ScriptNS       int64      `json:"script_ns,omitempty"`
	LogicCalls     int        `json:"logic_calls,omitempty"`
	ScriptCalls    int        `json:"script_calls,omitempty"`
}

type sharedPayload struct {
	item         Resource
	triangles    int
	dependencies []assets.GUID
	ordinal      int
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

func storage[T any](s []T) uint64 {
	return uint64(cap(s)) * uint64(reflect.TypeFor[T]().Size())
}

// The CPU estimate covers the asset's in-memory structure and the principal
// backing stores. GPUBytes is the full upload payload, before mip drops or
// driver padding. The renderer reports actual device totals separately.
func assetPayload(a assets.Asset) *sharedPayload {
	p := &sharedPayload{}
	x := &p.item
	x.Name = a.Kind().String()
	x.RAM = uint64(reflect.Indirect(reflect.ValueOf(a)).Type().Size())
	switch v := a.(type) {
	case *assets.Mesh:
		x.Name += " · " + v.Name
		x.RAM += storage(v.Vertices) + storage(v.Indices) + storage(v.Submeshes) + storage(v.Materials) + storage(v.Meshlets) + storage(v.LODs) + storage(v.Morphs)
		for _, lod := range v.LODs {
			x.RAM += storage(lod.Indices) + storage(lod.Meshlets)
		}
		for _, m := range v.Morphs {
			x.RAM += storage(m.Vertices) + storage(m.Position.Q) + storage(m.Normal.Q) + storage(m.Tangent.Q)
		}
		if v.Baked != nil {
			x.RAM += storage(v.Baked.Data)
		}
		x.GPU = uint64(v.GPUBytes())
		p.triangles = v.IndexCount() / 3
		p.dependencies = v.Materials
	case *assets.Texture:
		x.Name += " · " + v.Name
		x.RAM += storage(v.Mips)
		for _, m := range v.Mips {
			x.RAM += storage(m)
		}
		x.GPU = uint64(v.GPUBytes())
	case *assets.Material:
		x.Name += " · " + v.Name
		x.RAM += storage(v.Features)
		p.dependencies = v.Dependencies()
	case *assets.Model:
		x.Name += " · " + v.Name
		x.RAM += storage(v.Nodes) + storage(v.Bindings) + storage(v.Animations)
		for _, n := range v.Nodes {
			x.RAM += storage(n.Materials) + storage(n.Morphs)
		}
		p.dependencies = v.Dependencies()
	case *assets.Scene:
		if v.Container != nil {
			x.RAM += storage(v.Container.Chunks)
			for _, chunk := range v.Container.Chunks {
				x.RAM += storage(chunk.Data)
			}
		}
	case *assets.Blob:
		x.RAM += storage(v.Data)
	case *assets.Shader:
		x.Name += " · " + v.Name
		x.RAM += uint64(len(v.Source)) + storage(v.Files) + storage(v.Lines)
	}
	x.Name = strings.TrimSuffix(x.Name, " · ")
	return p
}

func (m *sceneMemory) link(i int, p *sharedPayload) bool {
	if p.last == i+1 {
		return false
	}
	p.last = i + 1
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
			n := len(t.String())
			if n == 0 {
				return
			}
			p = &sharedPayload{item: Resource{Name: "Text", RAM: uint64(n)}}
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
			m.arrays[a] = p
		}
		if m.link(i, p) && (a.Element() == core.KindText || asset) {
			for j := range n {
				m.value(i, a.At(j), asset)
			}
		}
	}
}

// Carry the remainder to the first owners so the sum of the rows is exact.
func profileShare(bytes uint64, owners, ordinal int) uint64 {
	n := bytes / uint64(owners)
	if uint64(ordinal) < bytes%uint64(owners) {
		n++
	}
	return n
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
	return Summarize(Measure(st, Subjects(st), reg))
}

// Measure divides shared resources across the supplied objects. It never
// loads missing assets or retains pointers into the world.
func Measure(st world.Store, nodes []Subject, reg assets.Registry) []Object {
	m := sceneMemory{registry: reg, files: make(map[assets.GUID]*sharedPayload), texts: make(map[core.Text]*sharedPayload), arrays: make(map[core.Array]*sharedPayload), links: make([][]*sharedPayload, len(nodes))}
	objects := make([]Object, len(nodes))
	types := st.Types()
	for i, n := range nodes {
		obj := &objects[i]
		obj.ID, obj.Name = n.ID, n.Name
		if entity, ok := st.Lookup(n.ID); ok {
			for j := range types.Len() {
				t := types.At(j)
				ptr := st.Get(entity, t.ID())
				if ptr == nil {
					continue
				}
				size := uint64(t.GoType().Size())
				obj.RAM += size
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
	}
	for i, links := range m.links {
		obj := &objects[i]
		for _, p := range links {
			part := p.item
			part.RAM = profileShare(part.RAM, part.Owners, p.ordinal)
			part.GPU = profileShare(part.GPU, part.Owners, p.ordinal)
			p.ordinal++
			obj.Resources = append(obj.Resources, part)
			obj.RAM += part.RAM
			if part.Owners > 1 {
				obj.SharedRAM += part.RAM
			}
			obj.GPU += part.GPU
			obj.Triangles += p.triangles
		}
	}
	return objects
}

// Snapshot accounts for every referenced asset once in the totals.
type Snapshot struct {
	Objects       []Object   `json:"objects"`
	Assets        []Resource `json:"assets"`
	SceneRAM      uint64     `json:"scene_ram_bytes"`
	UploadBytes   uint64     `json:"gpu_upload_bytes"`
	Triangles     int        `json:"triangles"`
	MissingAssets int        `json:"unloaded_assets"`
}

// Summarize combines object shares from a single measurement.
func Summarize(objects []Object) Snapshot {
	r := Snapshot{Objects: objects}
	// Reassemble each asset's shares, including rounding remainders.
	// Summing full payloads per object would inflate the scene total.
	index := make(map[string]int)
	for i := range r.Objects {
		o := &r.Objects[i]
		r.SceneRAM += o.RAM
		r.UploadBytes += o.GPU
		r.Triangles += o.Triangles
		for _, a := range o.Resources {
			if a.Asset == "" {
				continue
			}
			if j, found := index[a.Asset]; found {
				r.Assets[j].RAM += a.RAM
				r.Assets[j].GPU += a.GPU
				continue
			}
			index[a.Asset] = len(r.Assets)
			r.Assets = append(r.Assets, a)
			if a.Missing {
				r.MissingAssets++
			}
		}
	}
	return r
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
