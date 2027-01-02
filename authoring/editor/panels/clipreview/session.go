//go:build agentapi

package clipreview

import "github.com/trogonengine/trogon/authoring/editor/internal/draftreview"

func Open(d Draft) (*draftreview.Session[Proposal], error) {
	return draftreview.Open("animation", d, func(data []byte) (bool, Proposal, error) {
		req, err := parse(data)
		if err != nil || req.Op == "inspect" {
			return true, Proposal{}, err
		}
		p, err := d.propose(req)
		return false, p, err
	})
}
