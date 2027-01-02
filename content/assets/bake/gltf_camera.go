package bake

import (
	"fmt"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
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

func (im *gltfImport) readAttachments() error {
	d := im.doc
	if err := im.readCameras(); err != nil {
		return err
	}
	lights, err := im.readLights()
	if err != nil {
		return err
	}
	if len(lights) > 0 {
		im.nodeLights = make(map[int]*assets.ModelLight)
	}
	for i, n := range d.Nodes {
		if n == nil {
			return corrupt("node %d is null", i)
		}
		if n.Camera != nil && (*n.Camera < 0 || *n.Camera >= len(im.cameras)) {
			return corrupt("node %d uses camera %d of %d", i, *n.Camera, len(im.cameras))
		}
		if ext, ok := n.Extensions[punctualLights]; ok {
			var ref struct {
				Light *int `json:"light"`
			}
			if err := readLightExtension(ext, &ref); err != nil || ref.Light == nil {
				return corrupt("node %d has an invalid %s light reference", i, punctualLights)
			}
			if *ref.Light < 0 || *ref.Light >= len(lights) {
				return corrupt("node %d uses light %d of %d", i, *ref.Light, len(lights))
			}
			im.nodeLights[i] = &lights[*ref.Light]
		}
	}
	return nil
}
