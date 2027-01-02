package bake

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"fmt"
	"math"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

const punctualLights = "KHR_lights_punctual"

// qmuntal/gltf returns raw JSON unless the host application has registered
// its light extension. In that case the extension marshals to the same JSON.
func readLightExtension(ext, dst any) error {
	b, ok := ext.(json.RawMessage)
	if !ok {
		var err error
		b, err = json.Marshal(ext)
		if err != nil {
			return err
		}
	}
	return jsonv2.Unmarshal(b, dst)
}

// readLights reads the definitions once. Check even unused definitions
// and cap the array before growing the table, as for other glTF elements.
func (im *gltfImport) readLights() ([]assets.ModelLight, error) {
	ext, ok := im.doc.Extensions[punctualLights]
	if !ok {
		return nil, nil
	}
	var root struct {
		Lights jsontext.Value `json:"lights"`
	}
	if err := readLightExtension(ext, &root); err != nil || root.Lights.Kind() != '[' {
		return nil, corrupt("%s requires a lights array", punctualLights)
	}
	d := jsontext.NewDecoder(bytes.NewReader(root.Lights))
	_, _ = d.ReadToken() // opening bracket of the validated JSON array
	var lights []assets.ModelLight
	for d.PeekKind() != ']' {
		if len(lights) >= im.lim.MaxGLTFElements {
			return nil, fmt.Errorf("%w: more than %d lights", assets.ErrLimit, im.lim.MaxGLTFElements)
		}
		light, err := im.readLight(d)
		if err != nil {
			return nil, fmt.Errorf("%s light %d: %w", punctualLights, len(lights), err)
		}
		lights = append(lights, light)
	}
	if len(lights) == 0 {
		return nil, corrupt("%s lights array is empty", punctualLights)
	}
	return lights, nil
}

func (im *gltfImport) readLight(d *jsontext.Decoder) (assets.ModelLight, error) {
	var src struct {
		Type      string     `json:"type"`
		Name      string     `json:"name"`
		Color     [3]float32 `json:"color"`
		Intensity float32    `json:"intensity"`
		Range     *float64   `json:"range"`
		Spot      *struct {
			Inner float32  `json:"innerConeAngle"`
			Outer *float32 `json:"outerConeAngle"`
		} `json:"spot"`
	}
	src.Color = [3]float32{1, 1, 1}
	src.Intensity = 1
	var out assets.ModelLight
	if err := jsonv2.UnmarshalDecode(d, &src); err != nil {
		return out, corrupt("%v", err)
	}
	if len(src.Name) > im.lim.MaxStringBytes {
		return out, fmt.Errorf("%w: light name exceeds %d bytes", assets.ErrLimit, im.lim.MaxStringBytes)
	}
	out.Name, out.Color, out.Intensity = src.Name, src.Color, src.Intensity
	switch src.Type {
	case "point":
		out.Kind = assets.ModelLightPoint
	case "directional":
		out.Kind = assets.ModelLightDirectional
	case "spot":
		if src.Spot == nil {
			return out, corrupt("spot light requires a spot object")
		}
		out.Kind = assets.ModelLightSpot
		out.Inner, out.Outer = src.Spot.Inner, math.Pi/4
		if src.Spot.Outer != nil {
			out.Outer = *src.Spot.Outer
		}
		// glTF asks for inner < outer, but exporters write equal angles for
		// a hard edge.
		if out.Inner >= out.Outer {
			if out.Inner > out.Outer {
				im.warn(punctualLights, "light %q: its inner cone angle %v is larger than the outer one, %v; its edge is hard", src.Name, out.Inner, out.Outer)
			}
			out.Inner = math.Nextafter32(out.Outer, 0)
		}
	default:
		return out, corrupt("unknown light type %q", src.Type)
	}
	if src.Spot != nil && src.Type != "spot" {
		return out, corrupt("spot is only valid for a spot light")
	}
	if src.Range != nil {
		// Range is a distance in the source units. The node hierarchy
		// moves the emitter but its scale never stretches the range.
		out.Range = float32(mul(*src.Range, im.s.Scale))
		if out.Range <= 0 {
			return out, corrupt("light range must be positive")
		}
	}
	return out, out.Validate()
}
