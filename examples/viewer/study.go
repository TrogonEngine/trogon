package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/trogonengine/trogon/graphics/scene3d"
	"strings"
)

// Preserve the authored graph, geometry and effects. Apply the editable
// values from the live scene to that document in original mesh order.
func saveStudy(source string, root *object, inputs scene3d.ShaderInputs) ([]byte, error) {
	if root == nil || source == "" {
		return nil, errors.New("Open a playground study first")
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(source), &doc); err != nil {
		return nil, err
	}
	getKey := func(m map[string]any, key string) string {
		for k := range m {
			if strings.EqualFold(k, key) {
				return k
			}
		}
		return key
	}
	meshes, _ := doc[getKey(doc, "meshes")].([]any)
	var parts []*object
	root.Visit(func(o *object) {
		if o.Geometry != nil {
			parts = append(parts, o)
		}
	})
	if len(meshes) != len(parts) {
		return nil, errors.New("study geometry changed")
	}
	count := 0
	for i, val := range inputs.Uniforms {
		if val != (scene3d.Vec4{}) {
			count = i + 1
		}
	}
	for i, part := range parts {
		shape, ok := meshes[i].(map[string]any)
		if !ok || part.Material == nil {
			return nil, errors.New("invalid study mesh")
		}
		m := part.Material
		_, slots := part.Geometry.VertexInputs()
		for i := range inputs.Uniforms {
			if slots&(1<<i) != 0 {
				count = max(count, i+1)
			}
		}
		if m.Graph != nil {
			for _, n := range m.Graph.Nodes {
				if n.Op == "uniform" {
					count = max(count, int(n.Value)+1)
				}
			}
		}
		set := func(k string, v any) { shape[getKey(shape, k)] = v }
		set("position", part.Position)
		set("scale", part.Scale)
		delete(shape, getKey(shape, "rotation"))
		q := part.Rotation
		set("quaternion", scene3d.Vec4{q.V[0], q.V[1], q.V[2], q.W})
		set("color", fmt.Sprintf("#%06x", m.Hex()))
		set("roughness", m.Roughness)
		set("metallic", m.Metallic)
		if m.LineWidth != 0 {
			set("lineWidth", m.LineWidth)
		}
		if m.PointSize != 0 {
			set("pointSize", m.PointSize)
		}
	}
	doc[getKey(doc, "uniforms")] = inputs.Uniforms[:count]
	doc[getKey(doc, "shaderTime")] = inputs.Time
	doc[getKey(doc, "shaderPaused")] = inputs.Paused
	data, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	if len(data) > maxStudyBytes {
		return nil, errors.New("edited study exceeds 12 MiB")
	}
	return data, nil
}
