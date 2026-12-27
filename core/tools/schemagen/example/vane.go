package example

import (
	m "github.com/go-gl/mathgl/mgl32"
)

// Turn is a rotation under a name of its own.
type Turn m.Quat

// Vane is a weather vane. Its file calls the math package by a short name.
//
//god3:component name=example.vane id=4 version=1
type Vane struct {
	Top    m.Vec3 `god3:"id=1,name=top,class=authored,unit=m"`
	Facing Turn   `god3:"id=2,name=facing,class=runtime"`
}
