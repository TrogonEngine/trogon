package bake

import (
	"context"
	"testing"

	"github.com/qmuntal/gltf"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

func TestMeshoptColorFilter(t *testing.T) {
	for _, tc := range []struct {
		name        string
		stride      int
		both, valid bool
	}{
		{meshoptKHR, 4, false, true}, {meshoptKHR, 8, false, true}, {meshoptKHR, 12, false, false},
		{meshoptExt, 4, false, false}, {meshoptKHR, 4, true, false},
	} {
		data := make([]byte, 8)
		v := &gltf.BufferView{Buffer: 1, ByteLength: tc.stride, ByteStride: tc.stride, Extensions: gltf.Extensions{}}
		opt := meshoptView{Buffer: gltf.Index(0), ByteLength: len(data), ByteStride: tc.stride, Count: 1, Mode: "ATTRIBUTES", Filter: "COLOR"}
		v.Extensions[tc.name] = opt
		if tc.both {
			v.Extensions[meshoptExt] = opt
		}
		doc := &gltf.Document{ExtensionsRequired: []string{tc.name}, Buffers: []*gltf.Buffer{{ByteLength: len(data), Data: data}, {ByteLength: tc.stride}}, BufferViews: []*gltf.BufferView{v}}
		called := false
		err := ExpandGeometry(context.Background(), doc, assets.DefaultLimits(), func(ctx context.Context, kind string, options any, src []byte, size int) ([]byte, error) {
			called = true
			if kind != "meshopt" || options.(meshoptView).Filter != "COLOR" || size != tc.stride {
				t.Fatalf("invalid request: %s %+v", kind, options)
			}
			return make([]byte, size), nil
		})
		if called != tc.valid || (err == nil) != tc.valid {
			t.Fatalf("%+v, called %v, error %v", tc, called, err)
		}
	}
}
