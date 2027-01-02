//go:build agentapi

package headless

import "github.com/trogonengine/trogon/authoring/agents/agentapi"

// farm is the agent host's sim.farm backend, or nil when the project
// runs none.
func farm(o Options) *agentapi.Farm {
	if o.RunFarm == nil {
		return nil
	}
	return &agentapi.Farm{Dir: o.ScenarioDir, Run: o.RunFarm, Ticks: o.FarmTicks}
}
