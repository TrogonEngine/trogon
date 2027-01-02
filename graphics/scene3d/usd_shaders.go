package scene3d

import (
	"fmt"
	"math"

	"github.com/qmuntal/gltf"
)

func usdWrapName(mode gltf.WrappingMode) string {
	switch mode {
	case gltf.WrapClampToEdge:
		return "clamp"
	case gltf.WrapMirroredRepeat:
		return "mirror"
	}
	return "repeat"
}

func (w *usdWriter) material(id int, m *Material) {
	root := fmt.Sprintf("/Scene/Looks/Mat%d", id)
	w.write("        def Material \"Mat%d\"\n        {\n", id)
	w.write("            token outputs:surface.connect = <%s/Surface.outputs:surface>\n", root)
	w.write("            def Shader \"Surface\"\n            {\n                uniform token info:id = \"UsdPreviewSurface\"\n")
	textured := func(slot int) bool { return w.packaged && *m.mapSlots()[slot] != nil }
	connect := func(typ, field string, slot int, channel string) {
		w.write("                %s inputs:%s.connect = <%s/Map%d.outputs:%s>\n", typ, field, root, slot, channel)
	}
	scalar := func(field string, value float32) { w.write("                float inputs:%s = %g\n", field, value) }
	color := func(field string, value Vec3) {
		w.write("                color3f inputs:%s = (%g, %g, %g)\n", field, value[0], value[1], value[2])
	}
	if textured(MapBase) {
		connect("color3f", "diffuseColor", MapBase, "rgb")
	} else {
		color("diffuseColor", m.Base.Vec3())
	}
	if textured(MapBase) && (m.Blend || m.AlphaCutoff > 0) {
		connect("float", "opacity", MapBase, "a")
	} else {
		scalar("opacity", m.Base[3])
	}
	if m.AlphaCutoff > 0 {
		scalar("opacityThreshold", m.AlphaCutoff)
	}
	if textured(MapMetalRough) {
		connect("float", "roughness", MapMetalRough, "g")
		connect("float", "metallic", MapMetalRough, "b")
	} else {
		scalar("roughness", m.Roughness)
		scalar("metallic", m.Metallic)
	}
	if textured(MapNormal) {
		connect("normal3f", "normal", MapNormal, "rgb")
	}
	if textured(MapEmissive) {
		connect("color3f", "emissiveColor", MapEmissive, "rgb")
	} else {
		color("emissiveColor", m.Emissive)
	}
	if textured(MapOcclusion) {
		connect("float", "occlusion", MapOcclusion, "r")
	}
	scalar("ior", m.ior())
	scalar("clearcoat", m.Clearcoat)
	scalar("clearcoatRoughness", m.CoatRoughness)
	w.write("                token outputs:surface\n            }\n")
	var uvSets [2]bool
	for slot := MapBase; slot <= MapOcclusion; slot++ {
		if !textured(slot) {
			continue
		}
		im := *m.mapSlots()[slot]
		file, exists := w.files[im]
		if !exists {
			file = len(w.textures)
			w.files[im] = file
			w.textures = append(w.textures, im)
		}
		set := m.UVSet(slot)
		if !uvSets[set] {
			name := "st"
			if set != 0 {
				name = "st1"
			}
			w.write("            def Shader \"UV%d\"\n            {\n", set)
			w.write("                uniform token info:id = \"UsdPrimvarReader_float2\"\n                string inputs:varname = %q\n                float2 outputs:result\n            }\n", name)
			uvSets[set] = true
		}
		source := fmt.Sprintf("%s/UV%d.outputs:result", root, set)
		if tx := m.Transforms[slot]; tx != nil {
			t := flipTextureTransform(*tx)
			w.write("            def Shader \"Transform%d\"\n            {\n", slot)
			w.write("                uniform token info:id = \"UsdTransform2d\"\n                float2 inputs:in.connect = <%s>\n", source)
			w.write("                float2 inputs:scale = (%g, %g)\n                float inputs:rotation = %g\n                float2 inputs:translation = (%g, %g)\n", t.Scale[0], t.Scale[1], t.Rotation*180/math.Pi, t.Offset[0], t.Offset[1])
			w.write("                float2 outputs:result\n            }\n")
			source = fmt.Sprintf("%s/Transform%d.outputs:result", root, slot)
		}
		colorSpace := "raw"
		scale := Vec4{1, 1, 1, 1}
		var bias Vec3
		switch slot {
		case MapBase:
			scale = m.Base
			colorSpace = "sRGB"
		case MapMetalRough:
			scale[1] = m.Roughness
			scale[2] = m.Metallic
		case MapEmissive:
			scale = m.Emissive.Vec4(1)
			colorSpace = "sRGB"
		case MapNormal:
			v := factor(m.NormalScale)
			scale = Vec4{2 * v, 2 * v, 2, 1}
			bias = Vec3{-v, -v, -1}
		case MapOcclusion:
			scale[0] = factor(m.OcclusionStrength)
			bias[0] = 1 - scale[0]
		}
		w.write("            def Shader \"Map%d\"\n            {\n", slot)
		w.write("                uniform token info:id = \"UsdUVTexture\"\n                asset inputs:file = @./textures/map%d.png@\n", file)
		w.write("                float2 inputs:st.connect = <%s>\n                token inputs:sourceColorSpace = %q\n", source, colorSpace)
		w.write("                token inputs:wrapS = %q\n                token inputs:wrapT = %q\n", usdWrapName(m.Samplers[slot].S), usdWrapName(m.Samplers[slot].T))
		w.write("                float4 inputs:scale = (%g, %g, %g, %g)\n                float4 inputs:bias = (%g, %g, %g, 0)\n", scale[0], scale[1], scale[2], scale[3], bias[0], bias[1], bias[2])
		w.write("                float3 outputs:rgb\n                float outputs:r\n                float outputs:g\n                float outputs:b\n                float outputs:a\n            }\n")
	}
	w.write("        }\n")
}
