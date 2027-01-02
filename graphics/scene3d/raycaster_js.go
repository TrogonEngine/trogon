package scene3d

import "syscall/js"

// JSValue returns the same intersection record for pointer and XR events.
// Indices and barycentric weights follow the source primitive's vertex order.
func (h Hit) JSValue() js.Value {
	if h.Object == nil {
		return js.Null()
	}
	vec := func(v Vec3) any { return []any{v[0], v[1], v[2]} }
	var secondary any
	if h.HasUV1 {
		secondary = []any{h.UV1[0], h.UV1[1]}
	}
	return js.ValueOf(map[string]any{
		"name": h.Object.Name, "point": vec(h.Point), "normal": vec(h.Normal),
		"primitive": h.Primitive.String(), "face": h.Face, "distance": h.Distance,
		"uv": []any{h.UV[0], h.UV[1]}, "uv1": secondary, "barycentric": vec(h.Barycentric),
		"indices": []any{h.Indices[0], h.Indices[1], h.Indices[2]}, "distanceToRay": h.DistanceToRay,
	})
}
