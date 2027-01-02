package person

import (
	"context"
	"fmt"
	"sync"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/actors/characters"
	"github.com/trogonengine/trogon/actors/characters/presence"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// look is one of the people.
type look struct {
	name              string
	build, head, hair int
	skin, lips        uint32
	beard             float64
	iris, locks       uint32
	top, legs, trim   uint32
	shoes             uint32
}

// looks are everyone there is. The crowd repeats them in other heights.
func looks() []look {
	return []look{
		{name: "ana", build: 3, head: 0, hair: 2, skin: 0xe0ac8c, lips: 0xb8605a, iris: 0x5b7a4a, locks: 0x3a2216, top: 0xc4573c, legs: 0x39435c, trim: 0xf0e6d6, shoes: 0x4a2f22},
		{name: "bento", build: 1, head: 1, hair: 0, skin: 0x8a5a3c, lips: 0x7c4236, beard: .45, iris: 0x3a2416, locks: 0x15100e, top: 0x2f6f7a, legs: 0x3d3a36, trim: 0x224f58, shoes: 0x22201f},
		{name: "clara", build: 0, head: 0, hair: 3, skin: 0xf0c6a8, lips: 0xc26a64, iris: 0x4a7696, locks: 0x9a5a2a, top: 0xe2c25a, legs: 0x55604a, trim: 0xf4ecd8, shoes: 0x7a4b30},
		{name: "davi", build: 0, head: 1, hair: 1, skin: 0x5e3b28, lips: 0x5a2f28, beard: .25, iris: 0x2c1a10, locks: 0x0e0b0a, top: 0xd8d4c8, legs: 0x2c3a5a, trim: 0x8f2f2f, shoes: 0xb8b2a4},
		{name: "elza", build: 2, head: 2, hair: 2, skin: 0xd79c78, lips: 0xa85650, iris: 0x4b3520, locks: 0x8a8580, top: 0x6a4a7c, legs: 0x3a3440, trim: 0xd8c8e0, shoes: 0x2e2630},
		{name: "fabio", build: 2, head: 2, hair: 1, skin: 0xe8b596, lips: 0xb06a60, beard: .55, iris: 0x557088, locks: 0x5a3620, top: 0x4a6a3a, legs: 0x6a5a44, trim: 0x3a5230, shoes: 0x3c2a1e},
		{name: "gil", build: 1, head: 1, hair: 0, skin: 0xc88c64, lips: 0x9a5248, beard: .12, iris: 0x46301c, locks: 0x241812, top: 0x3a4a78, legs: 0x8a7a5e, trim: 0xe8e4da, shoes: 0x5a3a26},
		{name: "hana", build: 3, head: 2, hair: 3, skin: 0xedc09a, lips: 0xbc5c5c, iris: 0x2e1e14, locks: 0x120e10, top: 0x2f2f36, legs: 0x8c3a44, trim: 0xd0584e, shoes: 0x1c1a1c},
	}
}

// People is the catalog and the assets behind it.
type People struct {
	Rig     presence.Rig
	Parts   []presence.Part
	Presets []presence.Preset
	Assets  [][]byte // baked, for an asset source

	opening map[string]float64
}

// Names lists the presets.
func (p *People) Names() []string {
	out := make([]string, len(p.Presets))
	for i := range out {
		out[i] = p.Presets[i].ID
	}
	return out
}

// Config is a presence configuration with everyone in it.
func (p *People) Config() presence.Config {
	c := presence.DefaultConfig()
	c.Rigs, c.Parts, c.Presets = []presence.Rig{p.Rig}, p.Parts, p.Presets
	return c
}

// guid is the ID of the n-th asset of a kind.
func guid(kind, n int) assets.GUID {
	return assets.MustParseGUID(fmt.Sprintf("0193a000-0000-7000-8000-%012x", 0x50000+kind*0x1000+n))
}

const (
	meshAsset = iota
	modelAsset
	textureAsset
	materialAsset
)

// baked is a shape with the mesh made from it.
type baked struct {
	make   func() *shape
	levels int
	care   float32

	*shape
	mesh *assets.Mesh
	err  error
}

// bake makes shapes side by side.
func bake(all []*baked) error {
	g := core.NewTaskGroup(context.Background(), "people", nil)
	var left sync.WaitGroup
	for i, b := range all {
		left.Add(1)
		if err := g.Go(fmt.Sprint("shape ", i), func(context.Context) error {
			defer left.Done()
			b.shape = b.make()
			b.mesh, b.err = b.shape.mesh(b.levels, b.care)
			return nil
		}); err != nil {
			return err
		}
	}
	left.Wait()
	if err := g.Shutdown(time.Minute); err != nil {
		return err
	}
	for _, b := range all {
		if b.err != nil {
			return b.err
		}
	}
	return nil
}

// Make builds everyone, which takes about a second. The result can be shared:
// nothing changes it.
func Make() (*People, error) {
	var all, bodies, heads []*baked
	for _, b := range builds() {
		bodies = append(bodies, &baked{make: func() *shape { return bodyOf(b) }, levels: 6, care: 1})
	}
	for _, f := range features() {
		heads = append(heads, &baked{make: func() *shape { return headOf(f) }, levels: 6, care: 3})
	}
	eyes := &baked{make: eyesOf, levels: 4, care: 12}
	hair := map[[2]int]*baked{}
	all = append(append(append(all, bodies...), heads...), eyes)
	for _, l := range looks() {
		k := [2]int{l.hair, l.head}
		if hair[k] == nil {
			hair[k] = &baked{make: func() *shape { return hairOf(styles()[l.hair], features()[l.head]) }, levels: 6, care: 1}
			all = append(all, hair[k])
		}
	}
	if err := bake(all); err != nil {
		return nil, err
	}

	p := &People{Rig: presence.Rig{Rig: slots(), Joints: joints()}}
	model := &assets.Model{Name: RigID}
	for _, j := range p.Rig.Joints {
		model.Nodes = append(model.Nodes, assets.ModelNode{Name: j.Name, Parent: int32(j.Parent), Translation: j.Rest.Position, Rotation: [4]float32{0, 0, 0, 1}, Scale: [3]float32{1, 1, 1}})
	}
	skin := guid(modelAsset, 0)
	textures, materials := 0, 0
	meshes := map[*baked]assets.GUID{}
	for n, s := range all {
		id := guid(meshAsset, n)
		meshes[s] = id
		p.Assets = append(p.Assets, assets.EncodeMesh(id, s.mesh))
		b := assets.Binding{Node: uint32(len(model.Nodes)), Vertices: s.bind}
		for i, j := range p.Rig.Joints {
			b.Joints, b.InverseBind = append(b.Joints, uint32(i)), append(b.InverseBind, j.InverseBind)
		}
		node := assets.ModelNode{Name: s.name, Parent: -1, Rotation: [4]float32{0, 0, 0, 1}, Scale: [3]float32{1, 1, 1}, Mesh: id}
		for _, t := range s.targets {
			node.Morphs = append(node.Morphs, assets.NodeMorph{Name: t.name})
		}
		model.Nodes, model.Bindings = append(model.Nodes, node), append(model.Bindings, b)
	}
	p.opening = heads[0].openings()
	paint := func(name string, c rgb, rough float32, pic *picture, mips bool) uuid.UUID {
		m := assets.DefaultMaterial()
		m.Name, m.Metallic, m.Roughness = name, 0, rough
		m.BaseColor = [4]float32{float32(c[0]), float32(c[1]), float32(c[2]), 1}
		if pic != nil {
			t := guid(textureAsset, textures)
			textures++
			p.Assets = append(p.Assets, assets.EncodeTexture(t, pic.texture(name, mips)))
			m.Textures[assets.SlotBaseColor].Texture = t
			if !mips {
				m.Textures[assets.SlotBaseColor].Sampler = assets.Sampler{Mag: assets.FilterNearest, Min: assets.FilterNearest, Mip: assets.FilterNearest, WrapU: assets.WrapClamp, WrapV: assets.WrapClamp}
			} else {
				m.Textures[assets.SlotBaseColor].Sampler = assets.Sampler{WrapV: assets.WrapClamp}
			}
		}
		m.Features = m.DerivedFeatures()
		id := guid(materialAsset, materials)
		materials++
		p.Assets = append(p.Assets, assets.EncodeMaterial(id, &m))
		return uuid.UUID(id)
	}
	part := func(id, slot string, mesh assets.GUID, material uuid.UUID, morphs ...string) string {
		p.Parts = append(p.Parts, presence.Part{Part: characters.Part{ID: id, Slot: slot, Rig: RigID, BindPose: bindPose,
			Source: "generated by cmd/internal/crowd/person", Rights: "MIT", Morphs: morphs},
			Mesh: uuid.UUID(mesh), Material: material, Skin: uuid.UUID(skin)})
		return id
	}

	for _, l := range looks() {
		c := complexion{skin: hex(l.skin), lips: hex(l.lips), beard: l.beard, iris: hex(l.iris)}
		locks := hex(l.locks)
		white := rgb{1, 1, 1}
		body := part("body."+l.name, "body", meshes[bodies[l.build]], paint("clothes "+l.name, white, .85, clothes([numCells]rgb{
			cellTop: hex(l.top), cellLegs: hex(l.legs), cellShoes: hex(l.shoes), cellSkin: c.skin, cellTrim: hex(l.trim), cellSole: hex(0x2a2624)}), false))
		face := part("head."+l.name, "head", meshes[heads[l.head]], paint("face "+l.name, white, .56, faceOf(heads[l.head].shape, c, locks), true), Morphs()...)
		ball := part("eyes."+l.name, "eyes", meshes[eyes], paint("eyes "+l.name, white, .12, eyePicture(c.iris), true))
		top := part("hair."+l.name, "hair", meshes[hair[[2]int{l.hair, l.head}]], paint("hair "+l.name, locks, .62, nil, false))
		p.Presets = append(p.Presets, presence.Preset{Rig: RigID, Preset: characters.Preset{ID: l.name, Parts: []string{body, face, ball, top}}})
	}
	p.Assets = append(p.Assets, assets.EncodeModel(skin, model))
	return p, nil
}

// openings is how far apart the lips are in the middle, in metres, by viseme.
func (s *shape) openings() map[string]float64 {
	up, down := inside*(around+1)+around/4, inside*(around+1)+3*around/4
	out := map[string]float64{}
	for _, t := range s.targets {
		a, b := s.at[up].add(t.move[up]), s.at[down].add(t.move[down])
		out[t.name] = max(0, a[1]-b[1])
	}
	return out
}

// Opening is how far apart the lips are when a face has some weights, in
// metres.
func (p *People) Opening(weights []characters.Weight) float64 {
	sum := 0.0
	for _, w := range weights {
		sum += w.Value * p.opening[w.Morph]
	}
	return sum
}
