package physics

import (
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// MeshPlugin serves meshes from memory to a whole App.
type MeshPlugin struct {
	core.BasePlugin
	reg *meshRegistry
}

// NewMeshes returns a plugin that provides an asset registry of meshes,
// all ready.
func NewMeshes(meshes map[uuid.UUID]*assets.Mesh) *MeshPlugin {
	r := &meshRegistry{meshes: map[assets.GUID]*assets.Mesh{}, ready: true}
	for g, m := range meshes {
		r.meshes[assets.GUID(g)] = m
	}
	return &MeshPlugin{reg: r}
}

func (*MeshPlugin) ID() string { return "test.meshes" }

func (*MeshPlugin) Provides() []core.Capability { return []core.Capability{assets.CapAssets} }

func (p *MeshPlugin) Build(app *core.App) error {
	app.SetResource[assets.Registry](p.reg)
	return nil
}

func (*meshRegistry) NewScope(string) (assets.ScopeID, error) { return 1, nil }

func (*meshRegistry) ReleaseScope(assets.ScopeID) error { return nil }

func (*meshRegistry) Subscribe(func(assets.Event)) func() { return func() {} }

func (r *meshRegistry) Release(_ assets.ScopeID, h assets.Handle) error {
	r.guids[h-1] = assets.GUID{}
	return nil
}

// Held returns how many meshes were requested and not released.
func (p *MeshPlugin) Held() (n int) {
	for _, g := range p.reg.guids {
		if g != (assets.GUID{}) {
			n++
		}
	}
	return n
}

// Hold makes the meshes pending, or ready again.
func (p *MeshPlugin) Hold(hold bool) { p.reg.ready = !hold }

// Rebuilt returns how many times the space's BVH was built.
func Rebuilt(sp any) uint64 { return sp.(*space).rebuilt }
