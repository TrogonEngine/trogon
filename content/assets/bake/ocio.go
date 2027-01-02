package bake

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// OCIOTransform describes a colour-space conversion or display/view in a
// trusted OpenColorIO configuration. Python must provide PyOpenColorIO 2.
// Baking is offline. The player needs only the ordinary colour table.
type OCIOTransform struct {
	Python, Config, Input, Target, Display, View, Looks string
	Size                                                int
}

const ocioBake = `
import sys, PyOpenColorIO as ocio
config, src, dst, display, view, looks, size = sys.argv[1:]
b = ocio.Baker()
b.setConfig(ocio.Config.CreateFromFile(config))
b.setFormat("iridas_cube")
b.setInputSpace(src)
if dst:
    b.setTargetSpace(dst)
else:
    b.setDisplayView(display, view)
if looks:
    b.setLooks(looks)
b.setCubeSize(int(size))
sys.stdout.write(b.bake())
`

// Bake samples RGB in [0,1]. Use a scene or display table as appropriate
// for the chosen transform. Do not apply a display transfer function twice.
func (o OCIOTransform) Bake(ctx context.Context) (*gfx.ColorTable, error) {
	if o.Size == 0 {
		o.Size = 33
	}
	if o.Python == "" {
		o.Python = "python3"
	}
	if o.Config == "" || o.Input == "" || o.Size < 2 || o.Size > gfx.MaxColorCube || (o.Display == "") != (o.View == "") || (o.Display == "") == (o.Target == "") {
		return nil, errors.New("OCIO needs a config, input, supported cube size and either a target space or a display and view")
	}
	cmd := exec.CommandContext(ctx, o.Python, "-I", "-c", ocioBake, o.Config, o.Input, o.Target, o.Display, o.View, o.Looks, strconv.Itoa(o.Size))
	var log bytes.Buffer
	cmd.Stderr = &log
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, fmt.Errorf("OCIO: %w %s", err, strings.TrimSpace(log.String()))
	}
	t, err := gfx.ParseCube(out)
	if err != nil {
		return nil, err
	}
	if t.Size != o.Size {
		return nil, fmt.Errorf("OCIO: cube side %d, expected %d", t.Size, o.Size)
	}
	return t, nil
}
