//go:build agentapi

package headless

import (
	"io"
	"os"
	"strings"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
)

// openAudit opens the agent API's audit log: a directory (named with a
// trailing slash, or existing) gets the rotating segments of
// [agentapi.OpenAuditLog], such as a project's .engine/audit/; any other
// path is one file, appended.
func openAudit(path string) (io.WriteCloser, error) {
	if info, err := os.Stat(path); strings.HasSuffix(path, "/") || err == nil && info.IsDir() {
		return agentapi.OpenAuditLog(path)
	}
	return os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
}
