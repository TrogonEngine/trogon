package scenerender

import (
	"slices"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/graphics/render/resources/geometrypages"
)

// GeometryView is transient. Original compares the same scene against the
// ordinary mesh upload path. Returning to streaming starts a fresh selection.
type GeometryView struct {
	Debug    geometrypages.Debug
	Original bool
}

func (p *Plugin) geometrySource(id assets.GUID) string {
	if p.cfg.GeometrySource != nil {
		return p.cfg.GeometrySource(id)
	}
	return ""
}

// SetGeometryRules changes budgets between frames. Rebuild only meshes
// whose effective rule changed, so unrelated streams retain their residency.
func (p *Plugin) SetGeometryRules(next assets.GeometryRules) error {
	if err := next.Validate(); err != nil {
		return err
	}
	if slices.Equal(next, p.cfg.GeometryRules) {
		return nil
	}
	for g, e := range p.meshes {
		id := assets.GUID(g)
		source := p.geometrySource(id)
		if next.Resolve(id, source) != p.cfg.GeometryRules.Resolve(id, source) {
			e.rev = 0
		}
	}
	p.cfg.GeometryRules = slices.Clone(next)
	p.snapshot.drop()
	p.last = lastFrame{}
	return nil
}

// SetGeometryView changes the inspection mode between frames. Colour
// changes and freezes do not rebuild meshes.
func (p *Plugin) SetGeometryView(next GeometryView) {
	if p.geometryView == next {
		return
	}
	p.geometryView = next
	p.snapshot.drop()
	p.last = lastFrame{}
}

// GeometrySelection returns the currently drawn pages for a submesh.
func (p *Plugin) GeometrySelection(id assets.GUID, submesh int, dst []geometrypages.SelectedPage) []geometrypages.SelectedPage {
	e := p.meshes[id.UUID()]
	if e == nil || e.stream == nil || submesh < 0 || submesh >= len(e.stream.parts) {
		return dst
	}
	return e.stream.parts[submesh].stream.Selection(dst)
}
