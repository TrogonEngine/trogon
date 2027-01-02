package scene3d

import (
	"context"
	"errors"
	"fmt"

	"github.com/trogonengine/trogon/content/assets/bake"
)

// DecodeFBX reads a binary or ASCII FBX in metres, with Y up. It returns
// a detached scene. A nil resolver permits only embedded textures.
func DecodeFBX(ctx context.Context, data []byte, resolve ResourceResolver) (*Object, error) {
	model, err := bake.ExpandFBX(ctx, data, assetDecoder())
	if err != nil {
		return nil, fmt.Errorf("scene3d: FBX: %w", err)
	}
	if resolve != nil {
		// Apply the source budget as well as the expanded GLB budget.
		// The glTF reader caches repeated references before calling us.
		remaining := maxFile - len(data)
		read := resolve
		resolve = func(ctx context.Context, name string) ([]byte, error) {
			resource, err := read(ctx, name)
			if err != nil {
				return nil, err
			}
			if len(resource) > remaining {
				return nil, errors.New("scene3d: FBX resource budget exceeded")
			}
			remaining -= len(resource)
			return resource, nil
		}
	}
	o, err := decodeBinary(ctx, model, resolve)
	if err != nil {
		return nil, fmt.Errorf("scene3d: FBX: %w", err)
	}
	return o, nil
}
