package bake

import (
	"context"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

const maxFBXBytes = 64 << 20

// ExpandFBX converts ASCII or binary FBX to an intermediate binary glTF
// document. Relative texture URIs are left for the caller's resource resolver.
// No external files are opened by the decoder.
func ExpandFBX(ctx context.Context, data []byte, decoder Decoder) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(data) > maxFBXBytes {
		return nil, assets.ErrLimit
	}
	if len(data) < 16 {
		return nil, corrupt("truncated FBX")
	}
	c := codecs{runExternal: decoder}
	defer c.close()
	model, err := c.run(ctx, "fbx", nil, data, -1)
	if err != nil {
		return nil, err
	}
	if len(model) > maxFBXBytes {
		return nil, assets.ErrLimit
	}
	return model, nil
}
