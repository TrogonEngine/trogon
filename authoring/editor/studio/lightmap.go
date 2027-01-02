package studio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/design/staticlight"
	"github.com/trogonengine/trogon/content/assets/bake/gi"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Snapshot the loaded rigid objects on the editor thread. Only owned mesh
// arrays and numeric light data cross into the asset worker.
func (e *studio) bakeLightmap() {
	if e.none() {
		e.fail(errors.New("select a static mesh to bake"))
		return
	}
	selected := e.current().id
	var scene staticlight.Scene
	var objects []staticlight.Object
	var target staticlight.Object
	meshes, instances, sun := e.rigidObjects(true)
	for _, n := range e.nodes {
		if n.hidden {
			continue
		}
		if l := n.light; l != nil && l.Type == uint8(gfx.LightPoint) {
			scene.Lights = append(scene.Lights, gi.PointLight{Position: n.pose.Position, Color: l.Color.Mul(l.Intensity), Range: l.Range})
		}
	}
	for _, in := range instances {
		o := staticlight.Object{Mesh: meshes[in.Mesh], Albedo: in.Color.Vec3(), Transform: in.Transform}
		objects = append(objects, o)
		if in.Entity == selected {
			target = o
		}
	}
	if target.Mesh == nil {
		e.fail(errors.New("select a loaded, visible static mesh"))
		return
	}
	scene.Sun = gi.Sun{Direction: sun.Direction, Color: sun.Color}
	sky := sun.Color.Mul(sun.Ambient)
	scene.Sky = gi.Sky{Zenith: sky, Horizon: sky, Ground: sky}
	e.openAssetPanel()
	if e.assetPanel == nil || e.library == nil {
		e.fail(errors.New("lightmap baking needs a project with an asset library"))
		return
	}
	out := filepath.Join(".author", "lightmaps", fmt.Sprintf("%s-%d.json", selected, time.Now().UnixNano()))
	e.assetJob("Baking directional lightmap…", func(ctx context.Context, root *os.Root, res *assetResult, _ func(assetStep)) error {
		for _, o := range objects {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := scene.Add(o); err != nil {
				return err
			}
		}
		size := max(128, 4*int(math.Ceil(math.Sqrt(float64(len(target.Mesh.Indices)/3)))))
		result, err := scene.BakeContext(ctx, target, size, gi.Options{Samples: 32, Bounces: 2})
		if err != nil {
			return err
		}
		if err := saveRenderAsset(root, out, func(w io.Writer) error { return json.NewEncoder(w).Encode(result) }); err != nil {
			return err
		}
		res.note = "Saved " + out
		return nil
	})
}

func saveRenderAsset(root *os.Root, out string, encode func(io.Writer) error) error {
	if err := root.MkdirAll(filepath.Dir(out), 0755); err != nil {
		return err
	}
	f, err := root.OpenFile(out, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	if err = errors.Join(encode(f), f.Close()); err != nil {
		_ = root.Remove(out)
	}
	return err
}
