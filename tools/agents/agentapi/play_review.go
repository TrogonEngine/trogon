//go:build agentapi

package agentapi

import (
	"context"
	"encoding/json"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

// Encode on the app goroutine. Hosts can reuse their bounded history buffers.
func (p *Plugin) playHistory(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	if _, err := decode[struct{}](params); err != nil {
		return nil, err
	}
	var raw json.RawMessage
	err := p.do(ctx, func() error {
		g, err := p.playable()
		if err != nil {
			return err
		}
		if g.History == nil {
			return errorf(core.CodeNotFound, "this game has no shared history")
		}
		raw, err = json.Marshal(g.History())
		return err
	})
	return raw, err
}

func (p *Plugin) playProfile(ctx context.Context, _ *conn, params json.RawMessage) (any, error) {
	q, err := decode[agent.PlayProfileParams](params)
	if err != nil {
		return nil, err
	}
	var raw json.RawMessage
	err = p.do(ctx, func() error {
		g, err := p.playable()
		if err != nil {
			return err
		}
		if g.Profile == nil {
			return errorf(core.CodeNotFound, "this game has no shared profiler")
		}
		result, err := g.Profile(q)
		if err != nil {
			return errorf(core.CodeInvalid, "%s", err)
		}
		raw, err = json.Marshal(result)
		return err
	})
	return raw, err
}

func (p *Plugin) playEdit(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	edit, err := decode[agent.PlayEditParams](params)
	if err != nil {
		return nil, err
	}
	if edit.Object == "" || len(edit.Position) != 3 {
		return nil, errorf(core.CodeInvalid, "give an object ID and three local coordinates")
	}
	res := new(agent.PlayResult)
	return res, p.do(ctx, func() error {
		g, err := p.playable()
		if err != nil {
			return err
		}
		if g.Edit == nil {
			return errorf(core.CodeNotFound, "this game has no live editing")
		}
		acquired := p.play.owner == 0
		if _, err := p.takeGame(c.sess); err != nil {
			return err
		}
		if err := g.Edit(edit); err != nil {
			if acquired {
				p.releaseGame(c.sess.id)
			}
			return errorf(core.CodeInvalid, "%s", err)
		}
		p.play.spoiled = "the agent edited the live world"
		if g.Activity != nil {
			g.Activity(agent.PlayActivity{Method: agent.MethodPlayEdit, Session: c.sess.id, Agent: c.sess.agentID, Edit: &edit})
		}
		return p.playState(c.sess, g, nil, res)
	})
}
