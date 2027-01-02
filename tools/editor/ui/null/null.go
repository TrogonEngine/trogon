// Package null records game UI without creating a window or a device.
package null

import (
	"image"

	"github.com/trogonengine/trogon/foundation/core/contracts/ui"
)

type Host struct {
	Panel  ui.Panel
	Packet ui.Packet
}

func (h *Host) ShowPacket(p *ui.Packet) {
	h.Packet = *p
	h.Panel = h.Packet.Panel()
}

func (h *Host) Show(p ui.Panel) {
	h.Packet.Pack(p)
	h.Panel = p
}

// Null has no pixel surface. Tests can select an action by row on Panel.
func (*Host) Image() *image.RGBA   { return nil }
func (*Host) Hit(_, _ float32) int { return -1 }
