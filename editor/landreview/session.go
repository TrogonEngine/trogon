//go:build agentapi

package landreview

import "github.com/trogonengine/trogon/editor/internal/draftreview"

func Open(d Draft) (*draftreview.Session[Proposal], error) {
	return draftreview.Open("terrain", d, d.process)
}
