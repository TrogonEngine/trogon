//go:build !trogon_rayquery || rust || (js && wasm)

package wgpu

import (
	gw "github.com/trogonengine/gpu"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func requestRayQueries(*gw.DeviceDescriptor, gfx.Backend, *gw.Adapter) {}

type raySceneRef struct{}

func (raySceneRef) release() {}
