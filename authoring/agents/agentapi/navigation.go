//go:build agentapi

package agentapi

import (
	"context"
	"encoding/json"

	"github.com/trogonengine/trogon/authoring/editor/panels/navpreview"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

func (p *Plugin) probeNavigation(ctx context.Context, _ *conn, params json.RawMessage) (any, error) {
	req, err := decode[agent.NavigationParams](params)
	if err != nil {
		return nil, err
	}
	point := func(a []float64) navpreview.Point { return navpreview.Point{X: a[0], Y: a[1], Z: a[2]} }
	if len(req.Start) != 3 || len(req.Goal) != 3 {
		return nil, errorf(core.CodeInvalid, "start and goal must each contain x, y, z")
	}
	var result agent.NavigationResult
	err = p.do(ctx, func() error {
		w, _, err := p.world(req.World)
		if err != nil {
			return err
		}
		st, ok := world.StoreOf(w)
		if !ok {
			return errorf(core.CodeInvalid, "world has no scene store")
		}
		r, err := navpreview.Probe(st, navpreview.Options{Start: point(req.Start), Goal: point(req.Goal), Radius: req.Radius, Height: req.Height, Ignore: req.Ignore}, nil)
		if err != nil {
			return errorf(core.CodeInvalid, "%s", err)
		}
		result.Status, result.Metres, result.Polygons = r.Status, r.Metres, r.Polygons
		for _, p := range r.Path {
			result.Path = append(result.Path, [3]float64{p.X, p.Y, p.Z})
		}
		return nil
	})
	return result, err
}
