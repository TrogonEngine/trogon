//go:build !agentapi

package headless

// A release build of headless has no agent API (blueprint §10,
// compile-time exclusion): the flags exist so that asking for it says how
// to get it, and nothing of plugins/agentapi is linked
// (internal/arch/agentapi_test.go checks the build graph and the symbol table).

import (
	"errors"
	"flag"
)

type agentFlags struct{ socket *string }

func addAgentFlags(fs *flag.FlagSet) *agentFlags {
	return &agentFlags{socket: fs.String("agent-socket", "", "serve the agent API on this Unix socket (needs a build with -tags agentapi)")}
}

func (a *agentFlags) enabled() bool { return *a.socket != "" }

func (*agentFlags) serve(Options) error {
	return errors.New("this build has no agent API: build headless with -tags agentapi")
}
