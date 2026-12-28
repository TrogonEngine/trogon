//go:build nullbackend

package headless

// Built with -tags nullbackend, headless has the null render backend only:
// it links no GPU library and no FFI layer, so the binary loads no system
// library at run time (blueprint sections 1 and 15.16; checked by
// TestHeadlessNullBuildIsStatic in internal/arch/headless_test.go).

import (
	"fmt"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/render/null"
)

const backendNames = "null (this build has no GPU backend)"

func defaultBackend() gfx.Backend { return gfx.BackendNull }

func checkBackend(b gfx.Backend) error {
	if b != gfx.BackendNull {
		return fmt.Errorf("backend %q: this build has only the null backend (built with -tags nullbackend)", b)
	}
	return nil
}

// DevicePlugin returns the null device in nullbackend builds.
func DevicePlugin(Options) core.Plugin { return null.NewPlugin(null.Config{}) }
