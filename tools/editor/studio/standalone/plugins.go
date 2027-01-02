package standalone

import (
	"fmt"
	"runtime/debug"

	"github.com/trogonengine/trogon/foundation/core"
)

// Constructor failures happen before studio.Run can report an opening
// error. Let the parent recover the session in the previous executable.
func constructPlugin(module string, factory func() core.Plugin) (p core.Plugin, err error) {
	defer func() {
		if v := recover(); v != nil {
			p = nil
			err = fmt.Errorf("starting plugin %s: %v\n%s", module, v, debug.Stack())
		}
	}()
	p = factory()
	if p == nil {
		return nil, fmt.Errorf("plugin %s returned nil", module)
	}
	return p, nil
}
