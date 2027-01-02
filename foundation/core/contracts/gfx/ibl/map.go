// Package ibl defines the prefiltered sky textures shared by the offline
// baker and renderer. It does not require a graphics device.
package ibl

import (
	"encoding/binary"
	"fmt"
	"math/bits"
)

const (
	IrradianceSize = 8
	BRDFSize       = 32
	texelBytes     = 8
)

// Map stores linear RGBA16Float texels in little endian order. Each cube
// contains +X, -X, +Y, -Y, +Z and -Z in order. Specular starts at Size
// squared with roughness zero and ends at roughness one. Irradiance is
// diffuse light divided by pi. BRDF contains scale and bias in R and G.
// Once published in a frame packet, all data must stay immutable.
type Map struct {
	Size       uint32
	Specular   [][6][]byte
	Irradiance [6][]byte
	BRDF       []byte
}

// Mips returns the level count used by the renderer.
func Mips(size uint32) uint32 { return min(6, uint32(bits.Len32(size))) }

func validSize(size uint32) bool { return size >= 8 && size <= 256 && size&(size-1) == 0 }

// Validate checks all lengths and rejects non-finite half floats before upload.
func (m *Map) Validate() error {
	if m == nil || !validSize(m.Size) {
		return fmt.Errorf("ibl: expected a power-of-two face size from 8 to 256")
	}
	if uint32(len(m.Specular)) != Mips(m.Size) {
		return fmt.Errorf("ibl: invalid mip count %d", len(m.Specular))
	}
	for i, level := range m.Specular {
		for face, p := range level {
			if err := checkTexture(p, m.Size>>i); err != nil {
				return fmt.Errorf("ibl: specular mip %d face %d: %w", i, face, err)
			}
		}
	}
	for face, p := range m.Irradiance {
		if err := checkTexture(p, IrradianceSize); err != nil {
			return fmt.Errorf("ibl: irradiance face %d: %w", face, err)
		}
	}
	if err := checkTexture(m.BRDF, BRDFSize); err != nil {
		return fmt.Errorf("ibl: BRDF: %w", err)
	}
	return nil
}

func checkTexture(p []byte, n uint32) error {
	if len(p) != int(n*n)*texelBytes {
		return fmt.Errorf("expected %d bytes, got %d", n*n*texelBytes, len(p))
	}
	for i := 0; i < len(p); i += 2 {
		if binary.LittleEndian.Uint16(p[i:])&0x7c00 == 0x7c00 {
			return fmt.Errorf("non-finite component at byte %d", i)
		}
	}
	return nil
}
