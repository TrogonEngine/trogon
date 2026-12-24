package integration_test

import (
	"reflect"
	"testing"

	"github.com/trogonengine/trogon/core/contracts/gfx"
)

// TestPacketPointerFree walks the frame packet's types. The packet itself
// holds slices; nothing it lists may hold a pointer, so a packet can never
// lead the renderer back into the simulation, and the garbage collector
// has nothing to scan in its arrays. The exceptions are the baked
// environment and irradiance and the map of the clouds, assets that do not
// change while any packet uses them.
func TestPacketPointerFree(t *testing.T) {
	baked := map[string]bool{"Environment.IBL": true, "Environment.Irradiance": true, "Environment.CloudCover.Map": true}
	packet := reflect.TypeFor[gfx.FramePacket]()
	for f := range packet.Fields() {
		typ := f.Type
		if typ.Kind() == reflect.Slice {
			typ = typ.Elem()
		}
		if typ == reflect.TypeFor[gfx.Environment]() {
			for g := range typ.Fields() {
				if path := pointerIn(g.Type, "Environment."+g.Name); path != "" && !baked[path] {
					t.Errorf("%s holds a pointer", path)
				}
			}
			continue
		}
		if path := pointerIn(typ, "FramePacket."+f.Name); path != "" {
			t.Errorf("%s holds a pointer", path)
		}
	}
	type bad struct{ A [2]struct{ Name string } }
	if pointerIn(reflect.TypeFor[bad](), "bad") != "bad.A[].Name" {
		t.Error("the walk missed a string")
	}
}

// pointerIn returns the path of the first part of typ that holds a
// pointer, or "".
func pointerIn(typ reflect.Type, path string) string {
	switch typ.Kind() {
	case reflect.Array:
		return pointerIn(typ.Elem(), path+"[]")
	case reflect.Struct:
		for f := range typ.Fields() {
			if p := pointerIn(f.Type, path+"."+f.Name); p != "" {
				return p
			}
		}
		return ""
	case reflect.Pointer, reflect.Slice, reflect.Map, reflect.Chan, reflect.Func, reflect.Interface, reflect.String, reflect.UnsafePointer:
		return path
	}
	return ""
}
