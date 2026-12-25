package bake

import (
	"fmt"

	"github.com/trogonengine/trogon/core/contracts/assets"
)

func (im *gltfImport) readCameras() error {
	im.cameras = make([]assets.ModelCamera, len(im.doc.Cameras))
	metres := func(v float64) float32 { return float32(v * im.s.Scale) }
	for i, c := range im.doc.Cameras {
		if c == nil {
			return corrupt("camera %d is null", i)
		}
		if len(c.Name) > im.lim.MaxStringBytes {
			return fmt.Errorf("%w: camera %d name", assets.ErrLimit, i)
		}
		out := &im.cameras[i]
		out.Name = c.Name
		switch {
		case c.Type == "perspective" && c.Perspective != nil && c.Orthographic == nil:
			p := c.Perspective
			out.FovY, out.Near = float32(p.Yfov), metres(p.Znear)
			if p.Zfar != nil {
				out.Far = metres(*p.Zfar)
				if out.Far <= 0 {
					return corrupt("camera %d invalid far plane", i)
				}
			}
			if p.AspectRatio != nil {
				out.Aspect = float32(*p.AspectRatio)
				if out.Aspect <= 0 {
					return corrupt("camera %d invalid aspect ratio", i)
				}
			}
		case c.Type == "orthographic" && c.Orthographic != nil && c.Perspective == nil:
			p := c.Orthographic
			out.Kind = assets.ModelCameraOrthographic
			out.Near, out.Far = metres(p.Znear), metres(p.Zfar)
			out.XMag, out.YMag = metres(p.Xmag), metres(p.Ymag)
		default:
			return corrupt("camera %d invalid type or projection", i)
		}
		if err := out.Validate(); err != nil {
			return fmt.Errorf("camera %d: %w", i, err)
		}
	}
	return nil
}
