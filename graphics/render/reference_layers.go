package render

import (
	"fmt"
	"math"
	"regexp"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// ReferencePasses splits raw light before denoising. Primary mesh emission
// belongs to Emission, all four remaining terms belong to Indirect.
// After a volume scattering event the entire tail belongs to Scattering.
type ReferencePasses struct {
	PrimaryMesh, SecondaryMesh, Environment, Scattering, PhotonGather mgl32.Vec3
}

// Blend uses the same running mean as raw beauty for passes and shutter samples.
func (a *ReferencePasses) Blend(b ReferencePasses, weight float32) {
	a.PrimaryMesh = a.PrimaryMesh.Add(b.PrimaryMesh.Sub(a.PrimaryMesh).Mul(weight))
	a.SecondaryMesh = a.SecondaryMesh.Add(b.SecondaryMesh.Sub(a.SecondaryMesh).Mul(weight))
	a.Environment = a.Environment.Add(b.Environment.Sub(a.Environment).Mul(weight))
	a.Scattering = a.Scattering.Add(b.Scattering.Sub(a.Scattering).Mul(weight))
	a.PhotonGather = a.PhotonGather.Add(b.PhotonGather.Sub(a.PhotonGather).Mul(weight))
}

// ReferenceLightGroup assigns packet lights by zero-based index. Each
// light can belong to one group. The EXR writer adds the residual Other.
type ReferenceLightGroup struct {
	Name      string
	Lights    []int
	Sun, Moon bool
}

type ReferenceLightLayer struct {
	Name   string
	Pixels []mgl32.Vec3
}

// ReferenceCoverage refers to a packet instance, indexed from one like
// ReferencePixel.Object. A missed ray leaves the background uncovered.
type ReferenceCoverage struct {
	Object uint32
	Weight float32
}

// AddCoverage combines hits before ranking them for the EXR layers.
// Keep all identities until shutter and material aggregation are complete.
func AddCoverage(list []ReferenceCoverage, id uint32, weight float32) []ReferenceCoverage {
	for i := range list {
		if list[i].Object == id {
			list[i].Weight += weight
			return list
		}
	}
	return append(list, ReferenceCoverage{id, weight})
}

var referenceLayerName = regexp.MustCompile("^[a-zA-Z][a-zA-Z0-9_]{0,21}$")

func (c ReferenceSettings) lightTags(p *gfx.FramePacket) ([]uint32, error) {
	if len(c.LightGroups) == 0 {
		return nil, nil
	}
	if len(c.LightGroups) > 32 {
		return nil, fmt.Errorf("render: at most 32 light groups")
	}
	names := map[string]bool{"Other": true}
	tags := make([]uint32, 2+len(p.Lights))
	for i, g := range c.LightGroups {
		if names[g.Name] || !referenceLayerName.MatchString(g.Name) {
			return nil, fmt.Errorf("render: invalid or duplicate light group %q", g.Name)
		}
		names[g.Name] = true
		assign := func(k int) bool {
			if tags[k] != 0 {
				return false
			}
			tags[k] = uint32(i + 1)
			return true
		}
		if g.Sun && !assign(0) || g.Moon && !assign(1) {
			return nil, fmt.Errorf("render: duplicate celestial light in %q", g.Name)
		}
		for _, k := range g.Lights {
			if k < 0 || k >= len(p.Lights) || !assign(k+2) {
				return nil, fmt.Errorf("render: invalid or repeated light %d in %q", k, g.Name)
			}
		}
	}
	return tags, nil
}

// Local indices are reordered by shadow residency in the radiometric
// integrator. The scene integrator addresses the original packet directly.
func (r *Renderer) referenceTags(c ReferenceSettings, tags []uint32) []byte {
	if len(tags) == 0 {
		return nil
	}
	buf := make([]byte, len(tags)*4)
	for i, tag := range tags {
		putU32(buf[4*i:], tag)
	}
	if !c.Scene {
		for i, k := range r.referenceSlots(&r.views[0], len(tags)-2) {
			putU32(buf[(i+2)*4:], tags[k+2])
		}
	}
	return buf
}

func (r *Renderer) referenceCoverage(c ReferenceSettings, hits []ReferenceCoverage, count int, word func(int) uint32, offset int) ([]ReferenceCoverage, error) {
	batch := 1
	if c.Spectral {
		batch = 16
	}
	// Match the fixed initial and validation groups in reference.wgsl.
	cycles := c.Samples / batch
	validation := min(8, max(4, (cycles+3)/4)/2)
	pilot := (min(16, cycles/2) + validation) * batch
	denom := float32(c.Samples * max(1, c.DenoisePasses))
	if c.PathBudget != 0 {
		denom = float32(count * max(1, c.DenoisePasses))
	}
	weight := 1 / denom
	s := &r.rt
	// Keep the pilot share of the exposure constant even when production
	// stops early, just as for the beauty estimator in reference.wgsl.
	for j := range count {
		if c.PathBudget == 0 && j == pilot && count < c.Samples {
			if count <= pilot {
				return nil, fmt.Errorf("render: truncated reference coverage")
			}
			weight = float32(c.Samples-pilot) / (denom * float32(count-pilot))
		}
		id := word(offset + j)
		if id == 0 {
			continue
		}
		if int(id) > len(s.tlas.order) {
			return nil, fmt.Errorf("render: invalid matte hit %d", id)
		}
		object := uint32(s.instOrder[s.tlas.order[id-1]]) + 1
		mass := weight
		if c.weightedMattes() {
			invPDF := math.Float32frombits(word(offset + c.Samples + j))
			if !finite(invPDF) || invPDF < 0 {
				return nil, fmt.Errorf("render: invalid matte pupil weight")
			}
			if invPDF == 0 {
				continue
			}
			mass *= invPDF
		}
		hits = AddCoverage(hits, object, mass)
	}
	return hits, nil
}
