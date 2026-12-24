//go:build agentapi

package agentapi

// SetWorkspaceQuota sets p's workspace memory quota, for a test.
func (p *Plugin) SetWorkspaceQuota(n int64) { p.wsQuota = n }
