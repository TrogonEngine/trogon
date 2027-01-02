//go:build agentapi

package agentapi

import (
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

// Pause the start of an open while another goroutine revokes the token.
// The clock used to be sampled between token lookup and session insertion,
// allowing the new session to escape revocation.
func TestRevokeDuringOpen(t *testing.T) {
	started, proceed := make(chan struct{}), make(chan struct{})
	p := &Plugin{
		tokens:   []Token{{AgentID: "builder", Token: "test-token"}},
		sessions: make(map[uint32]*session),
		now: func() time.Time {
			close(started)
			<-proceed
			return time.Now()
		},
	}
	done := make(chan error, 1)
	go func() {
		_, err := p.open(agent.OpenParams{AgentID: "builder", Token: "test-token"})
		done <- err
	}()
	<-started
	p.Revoke("builder")
	close(proceed)
	if err := <-done; core.CodeOf(err) != core.CodeDenied || len(p.Sessions()) != 0 {
		t.Fatalf("revoked token opened a session: %v", err)
	}
}
