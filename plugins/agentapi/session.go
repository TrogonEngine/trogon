//go:build agentapi

package agentapi

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/trogonengine/trogon/contracts/agent"
	"github.com/trogonengine/trogon/core"
)

// apiError is an error with a stable code and, for busy and quota, a time
// to wait. It unwraps to a *core.CodedError so core.CodeOf reads it.
type apiError struct {
	code    core.ErrorCode
	msg     string
	retry   time.Duration
	details []string
	rev     uint64 // the named world's revision, when known
}

func (e *apiError) Error() string { return string(e.code) + ": " + e.msg }

func (e *apiError) Unwrap() error { return &core.CodedError{Code: e.code, Msg: e.msg} }

func errorf(code core.ErrorCode, format string, args ...any) *apiError {
	return &apiError{code: code, msg: fmt.Sprintf(format, args...)}
}

// session is one agent's session. Its fields other than those noted are
// used only by its connection's goroutine.
type session struct {
	id      uint32
	agentID string
	scopes  []agent.Scope

	calls, commands, entities, pixels, ticks bucket
	breaker                                  breaker
	camera                                   agent.Camera
	// capture is the session's last complete capture, served again while
	// nothing that draws it changes (viewport.go). Only the App
	// goroutine touches it.
	capture *captureCache

	// Guarded by Plugin.mu.
	workspaces []string
	leases     []string
	closed     bool
}

// author is the session's author on command batches.
func (s *session) author() core.Author { return core.Author{Kind: core.AuthorAgent, ID: s.id} }

// bucket is a token bucket.
type bucket struct {
	rate   agent.Rate
	tokens float64
	last   time.Time
}

func newBucket(r agent.Rate, now time.Time) bucket {
	return bucket{rate: r, tokens: float64(r.Burst), last: now}
}

// take removes n tokens, or reports how long to wait for them. A request
// larger than the burst can never pass; it gets quota with no wait, which
// tells the agent to reduce the request.
func (b *bucket) take(n int64, now time.Time, what string) error {
	if err := b.check(n, now, what); err != nil {
		return err
	}
	b.tokens -= float64(max(n, 0))
	return nil
}

// check refills the bucket and reports whether n tokens could be taken,
// without taking them.
func (b *bucket) check(n int64, now time.Time, what string) error {
	if n <= 0 {
		return nil
	}
	if n > b.rate.Burst {
		return &apiError{code: core.CodeQuota, msg: fmt.Sprintf("%d %s in one call; the limit is %d", n, what, b.rate.Burst)}
	}
	if dt := now.Sub(b.last).Seconds(); dt > 0 {
		b.tokens = math.Min(float64(b.rate.Burst), b.tokens+dt*b.rate.PerSecond)
	}
	b.last = now
	if b.tokens >= float64(n) {
		return nil
	}
	wait := time.Duration((float64(n) - b.tokens) / b.rate.PerSecond * float64(time.Second))
	return &apiError{code: core.CodeQuota, msg: fmt.Sprintf("%s quota exhausted (%g per second)", what, b.rate.PerSecond),
		retry: max(wait, time.Millisecond)}
}

// breaker pauses a session that repeats the same failing call (blueprint
// §10, circuit breaker): after breakerTrips identical failures in a row,
// that call is refused with quota for breakerCooldown.
type breaker struct {
	key   [32]byte
	fails int
	until time.Time
}

const (
	breakerTrips    = 5
	breakerCooldown = 2 * time.Second
)

func callKey(method string, params json.RawMessage) [32]byte {
	h := sha256.New()
	h.Write([]byte(method))
	h.Write([]byte{0})
	h.Write(params)
	var k [32]byte
	h.Sum(k[:0])
	return k
}

// check refuses a call that is the same as the one that tripped.
func (b *breaker) check(k [32]byte, now time.Time) error {
	if b.fails >= breakerTrips && k == b.key && now.Before(b.until) {
		return &apiError{code: core.CodeQuota, msg: "the same call failed repeatedly; change it or wait", retry: b.until.Sub(now)}
	}
	return nil
}

// record notes a call's outcome.
func (b *breaker) record(k [32]byte, failed bool, now time.Time) {
	switch {
	case !failed:
		b.fails = 0
	case k == b.key:
		b.fails++
	default:
		b.key, b.fails = k, 1
	}
	if b.fails >= breakerTrips {
		b.until = now.Add(breakerCooldown)
	}
}

// idemEntry is one idempotency key's stored result (blueprint §10: scoped
// to (agent, key), kept 24 h).
type idemEntry struct {
	payload [32]byte
	result  json.RawMessage
	expires time.Time
}

const (
	idemTTL = 24 * time.Hour
	idemMax = 4096
)

func idemKey(agentID, key string) string { return agentID + "\x00" + key }

// idemLookup returns the stored result for (agent, key), or nil. The same
// key with a different payload is invalid.
func (p *Plugin) idemLookup(agentID, key string, payload [32]byte) (json.RawMessage, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	e := p.idem[idemKey(agentID, key)]
	if e == nil || p.now().After(e.expires) {
		return nil, nil
	}
	if e.payload != payload {
		return nil, errorf(core.CodeInvalid, "idempotency key %q was used with a different batch", key)
	}
	return e.result, nil
}

// idemStore keeps a result, evicting expired entries and then the oldest
// when the store is full.
func (p *Plugin) idemStore(agentID, key string, payload [32]byte, result json.RawMessage) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.now()
	if len(p.idem) >= idemMax {
		var oldest string
		var oldestT time.Time
		for k, e := range p.idem {
			if now.After(e.expires) {
				delete(p.idem, k)
				continue
			}
			if oldest == "" || e.expires.Before(oldestT) {
				oldest, oldestT = k, e.expires
			}
		}
		if len(p.idem) >= idemMax {
			delete(p.idem, oldest)
		}
	}
	p.idem[idemKey(agentID, key)] = &idemEntry{payload: payload, result: result, expires: now.Add(idemTTL)}
}

// open authenticates a session.
func (p *Plugin) open(params agent.OpenParams) (*session, error) {
	if params.APIVersion != "" {
		major, _, _ := strings.Cut(params.APIVersion, ".")
		want, _, _ := strings.Cut(agent.APIVersion, ".")
		if major != want {
			return nil, errorf(core.CodeInvalid, "API version %s is not served; this server speaks %s", params.APIVersion, agent.APIVersion)
		}
	}
	var match *Token
	for i := range p.tokens {
		t := &p.tokens[i]
		same := subtle.ConstantTimeCompare([]byte(t.Token), []byte(params.Token)) == 1
		if same && t.AgentID == params.AgentID {
			match = t
		}
	}
	if match == nil {
		return nil, errorf(core.CodeDenied, "unknown agent or token")
	}
	now := p.now()
	l := p.limits
	s := &session{
		agentID:  match.AgentID,
		scopes:   slices.Clone(match.Scopes),
		calls:    newBucket(l.Calls, now),
		commands: newBucket(l.Commands, now),
		entities: newBucket(l.Entities, now),
		pixels:   newBucket(l.CapturePixels, now),
		ticks:    newBucket(l.Ticks, now),
		camera:   defaultCamera(),
	}
	p.mu.Lock()
	p.nextSess++
	s.id = p.nextSess
	p.sessions[s.id] = s
	p.mu.Unlock()
	return s, nil
}

// close ends a session: its leases are released and its workspaces are
// destroyed at the next safe point (blueprint §10, Lifecycle).
func (p *Plugin) close(s *session) {
	p.mu.Lock()
	if s.closed {
		p.mu.Unlock()
		return
	}
	s.closed = true
	delete(p.sessions, s.id)
	for _, w := range s.leases {
		if p.leases[w] == s.id {
			delete(p.leases, w)
		}
	}
	ws := slices.Clone(s.workspaces)
	p.mu.Unlock()
	if len(ws) == 0 || p.app == nil {
		return
	}
	// Fire and forget: the App may be shutting down, in which case every
	// world goes anyway.
	_ = p.app.Post(func() {
		for _, name := range ws {
			if w, ok := p.app.World(name); ok {
				if err := p.app.DestroyWorld(w); err != nil {
					p.log.Warn("agentapi: destroy workspace of a closed session", "world", name, "err", err)
				}
			}
		}
	})
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

// lease makes s the one agent writer of an edit world (blueprint §10,
// coarse leases, Stage A). Another session holding it gets busy.
func (p *Plugin) lease(s *session, world string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	holder, held := p.leases[world]
	if held && holder != s.id {
		return &apiError{code: core.CodeBusy, msg: fmt.Sprintf("%s has another agent writer (session %d)", world, holder), retry: time.Second}
	}
	if !held {
		p.leases[world] = s.id
		s.leases = append(s.leases, world)
	}
	return nil
}

// sessionList returns the sessions for session.list.
func (p *Plugin) sessionList() []agent.SessionInfo {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]agent.SessionInfo, 0, len(p.sessions))
	for _, s := range p.sessions {
		out = append(out, agent.SessionInfo{
			Session: s.id,
			AgentID: untrusted(s.agentID, "agent_id"),
			Worlds:  slices.Clone(s.workspaces),
			Leases:  slices.Clone(s.leases),
		})
	}
	slices.SortFunc(out, func(a, b agent.SessionInfo) int { return int(a.Session) - int(b.Session) })
	return out
}

// maxText is the cap on untrusted text fields.
const maxText = 128

// untrusted wraps untrusted text in its typed, capped field.
func untrusted(s, source string) agent.Text {
	t := agent.Text{Text: s, Source: source}
	if len(s) > maxText {
		cut := maxText
		for cut > 0 && s[cut]&0xC0 == 0x80 {
			cut-- // do not split a UTF-8 sequence
		}
		t.Text, t.Truncated = s[:cut], true
	}
	return t
}

// access checks that s may call m on the named world.
func (p *Plugin) access(s *session, m agent.MethodInfo, world string) error {
	if m.Mutates && p.readOnly.Load() {
		return errorf(core.CodeDenied, "the server is in read-only mode")
	}
	need := func(sc agent.Scope) error {
		if !agent.Holds(s.scopes, sc) {
			return errorf(core.CodeDenied, "%s needs scope %q", m.Name, sc)
		}
		return nil
	}
	switch m.Access {
	case agent.AccessRead:
		return need(agent.ScopeRead)
	case agent.AccessCapture:
		return need(agent.ScopeCapture)
	case agent.AccessFiles:
		return need(agent.ScopeFiles)
	case agent.AccessSim:
		kind, _, ok := agent.ParseWorld(world)
		if !ok {
			return errorf(core.CodeInvalid, "malformed world name %q: use edit:<doc>, ws:<id> or pie", world)
		}
		if kind == agent.WorldEdit {
			return errorf(core.CodeInvalid, "sim.* runs only in a workspace or pie, never on an edit world; create a ws:<id> world")
		}
		return need(agent.ScopeSim)
	case agent.AccessWrite:
		kind, doc, ok := agent.ParseWorld(world)
		if !ok {
			return errorf(core.CodeInvalid, "malformed world name %q: use edit:<doc>, ws:<id> or pie", world)
		}
		if kind == agent.WorldEdit {
			return need(agent.EditScope(doc))
		}
		return need(agent.ScopeSim)
	}
	return nil
}
