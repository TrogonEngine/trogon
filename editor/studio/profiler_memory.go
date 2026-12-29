package studio

import (
	"reflect"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/core/contracts/world"
)

// Component slots belong to one object. Interned values and resident assets
// can be referenced by several objects, even through different materials.
type profileItem struct {
	Name    string `json:"name"`
	RAM     uint64 `json:"ram_bytes"`
	GPU     uint64 `json:"gpu_upload_bytes"`
	Owners  int    `json:"owners"`
	Asset   string `json:"asset,omitempty"`
	Missing bool   `json:"missing,omitempty"`
}

type objectUsage struct {
	RAMChange      int64         `json:"ram_change_bytes,omitempty"`
	ID             uuid.UUID     `json:"id"`
	Name           string        `json:"name"`
	RAM            uint64        `json:"ram_bytes"`
	SharedRAM      uint64        `json:"shared_ram_bytes"`
	GPU            uint64        `json:"gpu_upload_bytes"`
	Triangles      int           `json:"triangles"`
	ComponentCount int           `json:"component_count"`
	Components     []profileItem `json:"components,omitempty"`
	Resources      []profileItem `json:"resources,omitempty"`
	LogicNS        int64         `json:"logic_ns,omitempty"`
	ScriptNS       int64         `json:"script_ns,omitempty"`
	LogicCalls     int           `json:"logic_calls,omitempty"`
	ScriptCalls    int           `json:"script_calls,omitempty"`
}

type sharedPayload struct {
	item         profileItem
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
			p = &sharedPayload{item: profileItem{Name: "Asset not loaded", Missing: true}}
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
			p = &sharedPayload{item: profileItem{Name: "Text", RAM: uint64(n)}}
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
			p = &sharedPayload{item: profileItem{Name: "Array", RAM: uint64(n) * uint64(reflect.TypeFor[core.Value]().Size())}}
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

func measureObjects(st world.Store, nodes []node, reg assets.Registry) []objectUsage {
	m := sceneMemory{registry: reg, files: make(map[assets.GUID]*sharedPayload), texts: make(map[core.Text]*sharedPayload), arrays: make(map[core.Array]*sharedPayload), links: make([][]*sharedPayload, len(nodes))}
	objects := make([]objectUsage, len(nodes))
	types := st.Types()
	for i, n := range nodes {
		obj := &objects[i]
		obj.ID, obj.Name = n.id, n.name
		if entity, ok := st.Lookup(n.id); ok {
			for j := range types.Len() {
				t := types.At(j)
				ptr := st.Get(entity, t.ID())
				if ptr == nil {
					continue
				}
				size := uint64(t.GoType().Size())
				obj.RAM += size
				obj.Components = append(obj.Components, profileItem{Name: t.Name(), RAM: size, Owners: 1})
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
		m.asset(i, assets.GUID(n.mesh.Mesh))
		m.asset(i, assets.GUID(n.mesh.Material))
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
