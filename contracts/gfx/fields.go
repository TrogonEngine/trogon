package gfx

import "github.com/trogonengine/trogon/core"

// DescribeField identifies asset slots and linear colour channels.
func (MeshInstance) DescribeField(f *core.FieldSchema) {
	switch f.ID {
	case 1:
		f.Reference = "asset:mesh"
	case 2:
		f.Reference = "asset:material"
	case 3:
		f.Colour = true
	}
}

// DescribeField names the light kinds in LightType order.
func (SceneLight) DescribeField(f *core.FieldSchema) {
	switch f.ID {
	case 1:
		f.Enum = "point|spot"
	case 2:
		f.Colour = true
	}
}

// DescribeField marks the camera clear colour as linear RGBA.
func (Camera) DescribeField(f *core.FieldSchema) {
	if f.ID == 3 {
		f.Colour = true
	}
}

// DescribeField marks the sun's linear RGB radiance.
func (Sun) DescribeField(f *core.FieldSchema) {
	if f.ID == 1 {
		f.Colour = true
	}
}
