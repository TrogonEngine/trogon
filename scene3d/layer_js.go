//go:build !scene3d_webgpu

package scene3d

import (
	"fmt"
	"strings"
	"syscall/js"

	"github.com/qmuntal/gltf"
)

func (r *glViewer) sampleMode(s Sampler) {
	filter := map[gltf.MinFilter]int{
		gltf.MinUndefined: 0x2703, gltf.MinNearest: 0x2600, gltf.MinLinear: 0x2601,
		gltf.MinNearestMipMapNearest: 0x2700, gltf.MinLinearMipMapNearest: 0x2701,
		gltf.MinNearestMipMapLinear: 0x2702, gltf.MinLinearMipMapLinear: 0x2703,
	}
	wrap := func(mode gltf.WrappingMode) int {
		switch mode {
		case gltf.WrapMirroredRepeat:
			return 0x8370
		case gltf.WrapClampToEdge:
			return 0x812f
		}
		return 0x2901
	}
	mag := 0x2601
	if s.Mag == gltf.MagNearest {
		mag = 0x2600
	}
	r.Call("texParameteri", texture2D, 0x2801, filter[s.Min])
	r.Call("texParameteri", texture2D, 0x2800, mag)
	r.Call("texParameteri", texture2D, 0x2802, wrap(s.S))
	r.Call("texParameteri", texture2D, 0x2803, wrap(s.T))
}

// The first eight texture units are the four core maps, environment pair,
// sun shadow and refraction copy. Additional samplers are allocated per draw.
// Several texture channels may use the same unit even with different UVs.
func (r *glViewer) layers(b *glBatch, keys [MapCount]textureKey) (string, error) {
	b.extra = b.extra[:0]
	var units [MapCount]int
	var mask int
	for i := MapOcclusion; i < MapCount; i++ {
		key := keys[i]
		if key.pixels == nil {
			continue
		}
		unit := -1
		for j, prev := range b.extra {
			if key == prev {
				unit = j
				break
			}
		}
		if unit < 0 {
			unit = len(b.extra)
			b.extra = append(b.extra, key)
		}
		mask |= 1 << i
		units[i] = unit
	}
	var code strings.Builder
	packed := len(b.extra) > r.maxLayers || b.mat.Graph.TextureMask() != 0
	if packed {
		var atlas atlasKey
		for i := MapOcclusion; i < MapCount; i++ {
			if keys[i].pixels != nil {
				atlas[i] = keys[i]
				atlas[i].transform = b.mat.Transforms[i]
			}
		}
		if err := b.mat.graphBindings(&atlas); err != nil {
			return "", err
		}
		a, err := r.atlases.get(atlas, atlasKey.build)
		if err != nil {
			return "", err
		}
		b.extra = append(b.extra[:0], a)
		fmt.Fprintf(&code, "vec4 layerValues[%d];\nfor(int j=%d;j<%d;j++){if((%d & (1<<j))!=0)layerValues[j]=atlasSample(j,rawUV(j));}\n", MapCount, MapOcclusion, MapCount, mask)
	}
	for i := MapOcclusion; i < MapCount; i++ {
		if mask&(1<<i) == 0 {
			continue
		}
		t := fmt.Sprintf("texture(layer%d,uv(%d))", units[i], i)
		if packed {
			t = fmt.Sprintf("layerValues[%d]", i)
		}
		switch i {
		case MapOcclusion:
			fmt.Fprintf(&code, "ao=mix(1.,%s.r,mapScale.z);\n", t)
		case MapClearcoat:
			fmt.Fprintf(&code, "coat.x*=%s.r;\n", t)
		case MapCoatRoughness:
			fmt.Fprintf(&code, "coat.y*=%s.g;\n", t)
		case MapCoatNormal:
			fmt.Fprintf(&code, "coatNormal=perturb(normalize(N),%s.xyz,mapScale.y)*faceSign;\n", t)
		case MapTransmission:
			fmt.Fprintf(&code, "glass.x*=%s.r;\n", t)
		case MapThickness:
			fmt.Fprintf(&code, "glass.z*=%s.g;\n", t)
		case MapIridescence:
			fmt.Fprintf(&code, "film.x*=%s.r;\n", t)
		case MapFilmThickness:
			fmt.Fprintf(&code, "film.z=mix(mapScale.w,film.z,%s.g);\n", t)
		case MapSheenColor:
			fmt.Fprintf(&code, "sheen.rgb*=%s.rgb;\n", t)
		case MapSheenRoughness:
			fmt.Fprintf(&code, "sheen.a*=%s.a;\n", t)
		case MapAnisotropy:
			fmt.Fprintf(&code, "vec3 flow=%s.rgb; coat.z*=flow.b; vec2 orient=flow.rg*2.-1.; if(dot(orient,orient)>1e-6) coat.w+=atan(orient.y,orient.x);\n", t)
		case MapSpecular:
			fmt.Fprintf(&code, "spec.a*=%s.a;\n", t)
		case MapSpecularColor:
			fmt.Fprintf(&code, "spec.rgb*=%s.rgb;\n", t)
		}
	}
	return code.String(), nil
}

func (r *glViewer) bindMap(unit int, key textureKey, tex js.Value) error {
	r.Call("activeTexture", texture0+unit)
	if key.pixels != nil {
		var err error
		tex, err = r.textures.get(key, r.texture)
		if err != nil {
			return err
		}
	}
	r.Call("bindTexture", texture2D, tex)
	return nil
}
