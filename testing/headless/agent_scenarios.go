//go:build agentapi

package headless

import "github.com/trogonengine/trogon/authoring/agents/agentapi"

// scenarios is the agent host's test.run and test.save backend, or nil
// when the project runs none.
func scenarios(o Options) *agentapi.Scenarios {
	if o.ScenarioDir == "" || o.RunScenario == nil {
		return nil
	}
	return &agentapi.Scenarios{Dir: o.ScenarioDir, Run: o.RunScenario}
}
