//go:build agentapi

package agentapi

// Agent controls and reconnect (blueprint §10, "Resuming a session",
// "Coarse leases" and the agents panel; M5.8):
//
//   - session.open returns a resume token. A session whose connection is
//     lost waits ResumeGraceSeconds, keeping its leases and workspaces;
//     session.resume on a new connection reattaches it, once per token.
//     After the grace period the session closes and a resume gets
//     restarting with the list of what was lost.
//   - A lease is released after LeaseIdleSeconds with no call from its
//     session; the next writer takes it.
//   - The human can break a lease, take an edit world over (agents asking
//     for it get busy until the human hands it back), pause a session (its
//     calls get busy), kick one (closed: leases released, workspaces
//     discarded, its next call denied until it opens a new session) or revoke an agent (its token
//     removed and its sessions kicked).
//   - Read-only is checked again when a mutating call commits, inside its
//     app.Do thunk, so a write queued before the switch is denied too. So
//     is the lease of an edit world, for the human may have taken it.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

const (
	resumeGrace = agent.ResumeGraceSeconds * time.Second
	leaseIdle   = agent.LeaseIdleSeconds * time.Second
)

// sessionCtl is a session's control state, guarded by Plugin.mu.
type sessionCtl struct {
	resume   string    // the token session.resume accepts; "" once used
	lastCall time.Time // the session's last call, for lease expiry
	detached time.Time // when its connection was lost; zero while attached
	paused   bool
	kicked   string // why the session was closed by the human, or ""
}

// controlState is the plugin's control state, guarded by Plugin.mu.
type controlState struct {
	human map[string]bool // edit worlds the human has taken over
	// resumed maps used and expired resume tokens to what was lost, so a
	// late resume is told what it lost.
	lost map[string][]string
}

func newResumeToken() string {
	var b [24]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// opened records a new session's control state and returns its resume
// token.
func (p *Plugin) opened(s *session) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	s.ctl.resume = newResumeToken()
	s.ctl.lastCall = p.now()
	return s.ctl.resume
}

// gate runs before every call of an open session: a closed session is
// denied, a paused one gets busy, and the call counts for its leases.
func (p *Plugin) gate(s *session) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if s.closed {
		why := s.ctl.kicked
		if why == "" {
			why = "the session is closed"
		}
		return errorf(core.CodeDenied, "%s; open a new session", why)
	}
	if s.ctl.paused {
		return &apiError{code: core.CodeBusy, msg: "the human paused this session", retry: 5 * time.Second}
	}
	s.ctl.lastCall = p.now()
	return nil
}

// detach is called when a session's connection ends without
// session.close: the session waits for session.resume.
func (p *Plugin) detach(s *session) {
	p.mu.Lock()
	if s.closed || s.ctl.resume == "" {
		p.mu.Unlock()
		p.close(s)
		return
	}
	s.ctl.detached = p.now()
	p.mu.Unlock()
	p.retirePlayer(s.id) // the game need not wait for a resume
	time.AfterFunc(resumeGrace+time.Millisecond, p.sweep)
}

// sweep closes sessions whose grace period has ended and releases leases
// idle for LeaseIdleSeconds.
func (p *Plugin) sweep() {
	now := p.now()
	var expired []*session
	p.mu.Lock()
	for _, s := range p.sessions {
		if !s.ctl.detached.IsZero() && now.Sub(s.ctl.detached) >= resumeGrace {
			expired = append(expired, s)
		}
	}
	for world, id := range p.leases {
		if s := p.sessions[id]; s != nil && now.Sub(s.ctl.lastCall) >= leaseIdle {
			p.releaseLocked(s, world)
		}
	}
	for _, s := range expired {
		p.ctl.remember(s.ctl.resume, lostList(s))
	}
	p.mu.Unlock()
	for _, s := range expired {
		p.close(s)
	}
}

func (c *controlState) remember(token string, lost []string) {
	if token == "" {
		return
	}
	if c.lost == nil {
		c.lost = map[string][]string{}
	}
	if len(c.lost) > 1024 {
		clear(c.lost)
	}
	c.lost[token] = lost
}

// lostList names what a session holds, for restarting's lost list.
func lostList(s *session) []string {
	out := make([]string, 0, len(s.leases)+len(s.workspaces))
	for _, l := range s.leases {
		out = append(out, "lease "+l)
	}
	for _, w := range s.workspaces {
		out = append(out, "workspace "+w)
	}
	for _, j := range s.jobs.names() {
		out = append(out, "job "+j)
	}
	return out
}

// releaseLocked drops s's lease on world. p.mu is held.
func (p *Plugin) releaseLocked(s *session, world string) {
	if p.leases[world] == s.id {
		delete(p.leases, world)
	}
	s.leases = slices.DeleteFunc(s.leases, func(w string) bool { return w == world })
}

// writeCheck runs in the app.Do thunk of every call that writes world: the
// human may have taken an edit world over, or given it to another agent,
// while the call waited in the queue.
func (p *Plugin) writeCheck(s *session, world string) error {
	if kind, _, _ := agent.ParseWorld(world); kind != agent.WorldEdit {
		return nil
	}
	return p.lease(s, world)
}

// humanCheck gives busy while the human has world. p.mu is held.
func (p *Plugin) humanCheck(world string) error {
	if p.ctl.human[world] {
		return &apiError{code: core.CodeBusy, msg: fmt.Sprintf("the human took %s over", world), retry: 5 * time.Second}
	}
	return nil
}

// leaseCheck runs in lease before granting world to s, with p.mu held: a
// world the human took over is busy, and a holder idle past
// LeaseIdleSeconds loses it.
func (p *Plugin) leaseCheck(s *session, world string) error {
	if err := p.humanCheck(world); err != nil {
		return err
	}
	if id, held := p.leases[world]; held && id != s.id {
		if h := p.sessions[id]; h == nil || p.now().Sub(h.ctl.lastCall) >= leaseIdle {
			if h != nil {
				p.releaseLocked(h, world)
			} else {
				delete(p.leases, world)
			}
		}
	}
	return nil
}

// vacant refuses a second session on c. One that the human closed is no
// longer in the way: its agent is told to open another.
func (c *conn) vacant() error {
	if c.sess == nil {
		return nil
	}
	c.p.mu.Lock()
	closed := c.sess.closed
	c.p.mu.Unlock()
	if !closed {
		return errorf(core.CodeInvalid, "this connection already has session %d", c.sess.id)
	}
	c.sess = nil
	return nil
}

// sessionResume serves session.resume.
func (p *Plugin) sessionResume(_ context.Context, c *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.ResumeParams](params)
	if err != nil {
		return nil, err
	}
	if err := c.vacant(); err != nil {
		return nil, err
	}
	if !p.tokenMatches(prm.AgentID, prm.Token) {
		return nil, errorf(core.CodeDenied, "unknown agent or token")
	}
	p.sweep()
	p.mu.Lock()
	var s *session
	for _, cand := range p.sessions {
		if cand.ctl.resume != "" && cand.ctl.resume == prm.Resume && cand.agentID == prm.AgentID {
			s = cand
		}
	}
	if s == nil {
		lost, known := p.ctl.lost[prm.Resume]
		p.mu.Unlock()
		if known {
			return nil, &apiError{code: core.CodeRestarting, msg: "the resume grace period ended; open a new session", details: append([]string{}, lost...)}
		}
		return nil, errorf(core.CodeDenied, "unknown or used resume token; open a new session")
	}
	if s.ctl.detached.IsZero() {
		p.mu.Unlock()
		return nil, errorf(core.CodeBusy, "session %d is still connected", s.id)
	}
	s.ctl.detached = time.Time{}
	s.ctl.lastCall = p.now()
	s.ctl.resume = newResumeToken()
	res := &agent.OpenResult{Session: s.id, APIVersion: agent.APIVersion, Scopes: s.scopes,
		Limits: p.limits, ReadOnly: p.readOnly.Load(), Resume: s.ctl.resume}
	p.mu.Unlock()
	c.sess = s
	res.Methods = p.methodLines(s, res.ReadOnly)
	return res, nil
}

// tokenMatches reports whether agentID holds token.
func (p *Plugin) tokenMatches(agentID, token string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, t := range p.tokens {
		if t.AgentID == agentID && constantEq(t.Token, token) {
			return true
		}
	}
	return false
}

// Sessions lists the open sessions, for the agents panel.
func (p *Plugin) Sessions() []agent.SessionInfo { return p.sessionList() }

// Pause pauses or resumes a session: while paused its calls get busy.
func (p *Plugin) Pause(session uint32, paused bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.sessions[session]
	if s == nil {
		return fmt.Errorf("agentapi: no session %d", session)
	}
	s.ctl.paused = paused
	p.presenceVersion.Add(1)
	return nil
}

// Kick closes a session: its leases are released, its workspaces
// discarded, and its next call is denied.
func (p *Plugin) Kick(session uint32) error {
	p.mu.Lock()
	s := p.sessions[session]
	if s == nil {
		p.mu.Unlock()
		return fmt.Errorf("agentapi: no session %d", session)
	}
	s.ctl.kicked = "the human closed this session"
	p.mu.Unlock()
	p.close(s)
	return nil
}

// Revoke removes an agent's token and kicks its sessions: their next call
// is denied and session.open with that token fails.
func (p *Plugin) Revoke(agentID string) {
	p.mu.Lock()
	p.tokens = slices.DeleteFunc(p.tokens, func(t Token) bool { return t.AgentID == agentID })
	var kick []*session
	for _, s := range p.sessions {
		if s.agentID == agentID {
			s.ctl.kicked = "the human revoked this agent's token"
			kick = append(kick, s)
		}
	}
	p.mu.Unlock()
	for _, s := range kick {
		p.close(s)
	}
}

// BreakLease releases whichever agent session holds world.
func (p *Plugin) BreakLease(world string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if id, ok := p.leases[world]; ok {
		if s := p.sessions[id]; s != nil {
			p.releaseLocked(s, world)
		} else {
			delete(p.leases, world)
		}
	}
}

// TakeOver breaks world's lease and keeps agents from writing and saving it
// until HandBack: the human is working there. That holds for calls that wait
// in the queue too.
func (p *Plugin) TakeOver(world string) {
	p.BreakLease(world)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ctl.human == nil {
		p.ctl.human = map[string]bool{}
	}
	p.ctl.human[world] = true
}

// HandBack lets agents write world again after TakeOver.
func (p *Plugin) HandBack(world string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.ctl.human, world)
}

// mutatingKey marks the context of a mutating call, for the commit check.
type mutatingKey struct{}

// withCall marks ctx with the calling session, for the scheduler, and
// with what the commit check needs to know of m.
func withCall(ctx context.Context, m agent.MethodInfo, s *session) context.Context {
	ctx = context.WithValue(ctx, sessionKey{}, s.id)
	if !m.Mutates {
		return ctx
	}
	return context.WithValue(ctx, mutatingKey{}, true)
}

// maintain runs the sweeps at most once a second, from calls: grace
// periods, idle leases and idle workspaces.
func (p *Plugin) maintain() {
	p.mu.Lock()
	now := p.now()
	due := now.Sub(p.maintained) >= time.Second
	if due {
		p.maintained = now
	}
	p.mu.Unlock()
	if due {
		p.sweep()
		p.expireWorkspaces()
	}
}

// commitCheck runs inside every app.Do thunk, at the safe point: a
// mutating call is denied if read-only mode was switched on while it
// waited in the queue.
func (p *Plugin) commitCheck(ctx context.Context) error {
	if ctx.Value(mutatingKey{}) != nil && p.readOnly.Load() {
		return errorf(core.CodeDenied, "the server switched to read-only mode before this call committed")
	}
	return nil
}
