//go:build !js

package scene3d

import (
	"encoding/binary"
	"errors"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
)

const testKernel = `
@group(0) @binding(0) var<storage,read> source:array<u32>;
@group(0) @binding(1) var<storage,read_write> output_values:array<u32>;
@compute @workgroup_size(4)
fn main(@builtin(global_invocation_id) id:vec3<u32>) {
    output_values[id.x]=source[id.x]*3u+id.x;
}
`

func TestComputeLimits(t *testing.T) {
	dev := null.New(null.Config{Lag: 2})
	defer func() {
		if err := dev.Close(); err != nil {
			t.Error(err)
		}
	}()
	for _, size := range []uint64{0, 3, 1 << 42} {
		if _, err := NewCompute(dev, testKernel, ComputeBuffer{Size: size}); err == nil {
			t.Fatal("bad storage size")
		}
	}
	c, err := NewCompute(dev, testKernel, ComputeBuffer{32, true}, ComputeBuffer{32, false})
	if err != nil {
		t.Fatal(err)
	}
	if c.Write(2, 0, make([]byte, 4)) == nil || c.Write(1, ^uint64(3), make([]byte, 8)) == nil || c.Read(0, 1, make([]byte, 4)) == nil || c.Dispatch(0, 1, 1) == nil {
		t.Fatal("unchecked range")
	}
	if err = c.Dispatch(2, 1, 1); err != nil {
		t.Fatal(err)
	}
	if err = c.Close(); err != nil {
		t.Fatal(err)
	}
	if c.Close() != nil || !errors.Is(c.Dispatch(2, 1, 1), gfx.ErrClosed) {
		t.Fatal("closed compute")
	}
}

func TestComputeVulkan(t *testing.T) {
	dev, err := wgpu.Open(wgpu.Config{Backend: gfx.BackendVulkan, NoFallback: true})
	if errors.Is(err, gfx.ErrNoAdapter) || errors.Is(err, gfx.ErrUnsupported) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Log(dev.Caps().Adapter)
	defer func() {
		if err := dev.Close(); err != nil {
			t.Error(err)
		}
	}()
	c, err := NewCompute(dev, testKernel, ComputeBuffer{32, true}, ComputeBuffer{32, false})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := c.Close(); err != nil {
			t.Error(err)
		}
	}()
	data := make([]byte, 32)
	for _, base := range []uint32{1, 99} {
		for j := range 8 {
			binary.LittleEndian.PutUint32(data[j*4:], base+uint32(j))
		}
		if err := c.Write(0, 0, data); err != nil {
			t.Fatal(err)
		}
		if err := c.Dispatch(2, 1, 1); err != nil {
			t.Fatal(err)
		}
		if err := c.Read(1, 0, data); err != nil {
			t.Fatal(err)
		}
		for j := range 8 {
			if got := binary.LittleEndian.Uint32(data[j*4:]); got != base*3+4*uint32(j) {
				t.Fatalf("index %d returned %d", j, got)
			}
		}
	}
}
