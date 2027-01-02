package studio

import (
	"fmt"
	"image"
	"math"
	"strings"

	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

const (
	maxMeshNodes     = 16384
	maxSkinJoints    = 4096
	maxMeshVertices  = 500000
	maxMeshTriangles = 500000
	maxMeshDeltas    = 4000000
	maxMeshImages    = 128
	maxImageBytes    = 16 << 20
	maxTextureBytes  = 32 << 20
	maxTextureSide   = 4096
	maxTexturePixels = 4096 * 4096
	maxPanelSide     = 8192
	maxPanelPixels   = 12000000
)

func meshLimit(what string, count, limit int) error {
	if count > limit {
		return fmt.Errorf("%s %d / %d", what, count, limit)
	}
	return nil
}

// Count before allocating or reading an accessor. The total is across
// all selected sources, including every primitive of a multi-part file.
func chargeMesh(what string, used *int, count, limit int) error {
	if count < 0 || count > math.MaxInt-*used {
		return fmt.Errorf("invalid %s count", what)
	}
	if err := meshLimit(what, *used+count, limit); err != nil {
		return err
	}
	*used += count
	return nil
}

func panelIssue(size image.Point) error {
	if err := meshLimit("Panel side", max(size.X, size.Y), maxPanelSide); err != nil {
		return err
	}
	return meshLimit("Panel pixels", size.X*size.Y, maxPanelPixels)
}

func (m *characterMesh) problem() error {
	if m.panelErr != nil {
		return m.panelErr
	}
	return m.issue
}

func (m *characterMesh) paintIssue(p painter, r image.Rectangle) {
	if m.problem() == nil || r.Dx() < 64 || r.Dy() < 80 {
		return
	}
	// Keep the source separate from the reason in narrow viewports.
	source, reason, found := strings.Cut(m.problem().Error(), ": ")
	if !found {
		source, reason = "", source
	}
	x, z := r.Min.X+16, r.Max.X-16
	height := 52
	if p.width(reason, theme.Small, false) > z-x {
		height += 34
	}
	box := image.Rect(r.Min.X+8, r.Min.Y+8, r.Max.X-8, r.Min.Y+8+height)
	p.box(box, 6, theme.Coal, theme.Warn)
	y := box.Min.Y + 5
	p.icon("warning", x+7, y+10, 14, theme.Warn)
	next := p.text(image.Rect(x+20, y, z, y+20), "Schematic", theme.Small, theme.Warn, false)
	if source != "" {
		p.text(image.Rect(next+8, y, z, y+20), source, theme.Caption, theme.Soft, false)
	}
	p.paragraph(x, z, y+21, reason, theme.Bright, 3)
}
