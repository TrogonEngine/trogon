//go:build !nullbackend

package headless

import (
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
)

// backendNames lists the backends this build offers, for the flag's help.
const backendNames = "software, vulkan, dx12, metal, gles or null"

// defaultBackend is the platform's primary backend.
func defaultBackend() gfx.Backend { return wgpu.PrimaryBackend() }

// checkBackend accepts every name; the wgpu plugin rejects unknown ones.
func checkBackend(gfx.Backend) error { return nil }

// DevicePlugin returns the gfx.device provider for a backend. The
// composition root is the only place that names a backend.
func DevicePlugin(o Options) core.Plugin {
	if o.Backend == gfx.BackendNull {
		return null.NewPlugin(null.Config{})
	}
	return wgpu.NewPlugin(wgpu.Config{Backend: o.Backend, Debug: o.Debug, Logger: o.Logger})
}
