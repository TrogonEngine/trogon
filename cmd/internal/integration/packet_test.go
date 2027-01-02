package integration_test

import (
	"reflect"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx/ibl"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
)

// TestPacketPointerFree walks the frame packet's types. The packet itself
// holds slices; nothing it lists may hold a pointer, so a packet can never
// lead the renderer back into the simulation, and the garbage collector
// has nothing to scan in its arrays. The baked lighting and both cloud maps
// are immutable assets for the lifetime of each packet.
func TestPacketPointerFree(t *testing.T) {
	packet := reflect.TypeFor[gfx.FramePacket]()
	for f := range packet.Fields() {
		typ := f.Type
		if typ.Kind() == reflect.Slice {
			typ = typ.Elem()
		}
		if path := pointerIn(typ, "FramePacket."+f.Name); path != "" {
			t.Errorf("%s holds a pointer", path)
		}
	}
	type bad struct{ A [2]struct{ Name string } }
	if pointerIn(reflect.TypeFor[bad](), "bad") != "bad.A[].Name" {
		t.Error("the walk missed a string")
	}
	type badCover struct {
		Map   *weather.CloudMap
		Other *weather.CloudMap
	}
	const cover = "FramePacket.Environment.UpperCloudCover"
	if pointerIn(reflect.TypeFor[badCover](), cover) != cover+".Other" {
		t.Error("the walk missed a pointer after a cloud map")
	}
	if pointerIn(reflect.TypeFor[*int](), cover+".Map") == "" {
		t.Error("the walk accepted a different pointer type for a cloud map")
	}
}

// pointerIn returns the first pointer outside the immutable assets, or "".
func pointerIn(typ reflect.Type, path string) string {
	switch path {
	case "FramePacket.Environment.IBL":
		if typ == reflect.TypeFor[*ibl.Map]() {
			return ""
		}
	case "FramePacket.Environment.Irradiance":
		if typ == reflect.TypeFor[*gfx.IrradianceVolume]() {
			return ""
		}
	case "FramePacket.Environment.CloudCover.Map", "FramePacket.Environment.UpperCloudCover.Map":
		if typ == reflect.TypeFor[*weather.CloudMap]() {
			return ""
		}
	}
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
