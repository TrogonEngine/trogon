//go:build agentapi

package agentapi

// Fair scheduling and workspace limits (blueprint §10, "Fair scheduling
// and quotas"; M5.9).
//
// Agent work reaches the App through app.Do, whose safe point runs before
// the frame's systems, so human input is served by the same frame however
// busy the agents are. On top of that, agent thunks share a budget of
// agentBudget a frame by deficit round-robin per session: a thunk is
// admitted while the frame's agent time plus the session's estimated cost
// stays within the budget, and a session that used more than its share
// waits while another session with credit is waiting. A thunk that is not
// admitted goes back to the queue for the next frame. The first thunk of a
// frame always runs, so a lone call larger than the budget still
// progresses; the per-batch limits keep such calls small.
//
// Workspaces idle for workspaceTTL are discarded, and the next call
// naming one is told it expired. A fork is checked against the memory
// quota before anything is allocated (forkQuota).

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

const (
	// agentBudget is the agent work a frame admits (proposal).
	agentBudget = 4 * time.Millisecond
	// workspaceTTL discards a workspace no call has named for this long
	// (proposal).
	workspaceTTL = 2 * time.Hour
)

// defaultWorkspaceQuota is a session's workspace memory quota (proposal).
const defaultWorkspaceQuota int64 = 512 << 20

// scheduler is the per-frame deficit round-robin. Its fields are used on
// the App goroutine only, except where noted.
type scheduler struct {
	frame   uint64 // frames seen, counted by the frame marker
	spent   time.Duration
	jobs    int
	deficit map[uint32]time.Duration
	est     map[uint32]time.Duration
	waiting map[uint32]bool // sessions deferred this frame
	last    map[uint32]bool // sessions deferred in the previous frame

	mu     sync.Mutex // guards marker and the stats
	marker bool       // a frame marker is posted
	prune  bool       // a session ended since the previous frame
	stats  FrameStats
}

// FrameStats summarise the agent work admitted per frame, for the bench
// and tests.
type FrameStats struct {
	Frames   int           // frames that ran agent work
	Max      time.Duration // the most agent work in one frame
	MaxMulti time.Duration // the most in a frame that ran two or more thunks
	Deferred int           // thunks sent to a later frame
}

// SchedulerStats returns the agent work admitted per frame so far.
func (p *Plugin) SchedulerStats() FrameStats {
	p.sched.mu.Lock()
	defer p.sched.mu.Unlock()
	return p.sched.stats
}

// sessionKey carries the calling session's id in a call's context.
type sessionKey struct{}

func sessionOfCtx(ctx context.Context) uint32 {
	id, _ := ctx.Value(sessionKey{}).(uint32)
	return id
}

// runScheduled runs fn at the safe point once the scheduler admits it.
func (p *Plugin) runScheduled(ctx context.Context, fn func() error) error {
	sid := sessionOfCtx(ctx)
	for {
		deferred := false
		err := p.app.Do(ctx, func() error {
			p.schema.Store(fmt.Sprintf("%016x", p.app.Schemas().Hash()))
			// The marker that starts the next frame's budget, posted from
			// the safe point so it runs first in the next one.
			p.ensureMarker()
			if sid != 0 {
				p.mu.Lock()
				active := p.sessions[sid] != nil
				p.mu.Unlock()
				if !active {
					return errorf(core.CodeDenied, "the session closed while the request was queued")
				}
			}
			if !p.admit(sid) {
				deferred = true
				return nil
			}
			start := time.Now()
			defer func() { p.charge(sid, time.Since(start)) }()
			if err := p.commitCheck(ctx); err != nil {
				return err
			}
			return fn()
		})
		if !deferred {
			return err
		}
	}
}

// ensureMarker posts the frame marker unless one is waiting. The marker
// runs first in the next safe point (anything posted after the current
// drain started runs after it) and starts the scheduler's new frame.
func (p *Plugin) ensureMarker() {
	sc := &p.sched
	sc.mu.Lock()
	if sc.marker {
		sc.mu.Unlock()
		return
	}
	sc.marker = true
	sc.mu.Unlock()
	if err := p.app.Post(p.frameMarker); err != nil {
		sc.mu.Lock()
		sc.marker = false
		sc.mu.Unlock()
	}
}

// frameMarker starts a frame: the budget is renewed and every session
// that waited gets its share of credit.
func (p *Plugin) frameMarker() {
	sc := &p.sched
	sc.mu.Lock()
	sc.marker = false
	sc.mu.Unlock()
	p.newFrame()
}

func (p *Plugin) newFrame() {
	sc := &p.sched
	sc.mu.Lock()
	prune := sc.prune
	sc.prune = false
	if sc.jobs > 0 {
		sc.stats.Frames++
		sc.stats.Max = max(sc.stats.Max, sc.spent)
		if sc.jobs > 1 {
			sc.stats.MaxMulti = max(sc.stats.MaxMulti, sc.spent)
		}
	}
	sc.mu.Unlock()
	if prune {
		// Only the App goroutine mutates scheduling state. Keep a detached
		// session's credit until its resume grace period actually expires.
		p.mu.Lock()
		for id := range sc.deficit {
			if id != 0 && p.sessions[id] == nil {
				delete(sc.deficit, id)
				delete(sc.est, id)
			}
		}
		for id := range sc.waiting {
			if id != 0 && p.sessions[id] == nil {
				delete(sc.waiting, id)
			}
		}
		p.mu.Unlock()
	}
	sc.frame++
	sc.spent, sc.jobs = 0, 0
	sc.last, sc.waiting = sc.waiting, map[uint32]bool{}
	if n := len(sc.last); n > 0 {
		share := agentBudget / time.Duration(n)
		for id := range sc.last {
			sc.deficit[id] = min(sc.deficit[id]+share, agentBudget)
		}
	}
	if sc.deficit == nil {
		sc.deficit, sc.est = map[uint32]time.Duration{}, map[uint32]time.Duration{}
	}
}

// admit decides whether a session's thunk runs in this frame.
func (p *Plugin) admit(sid uint32) bool {
	sc := &p.sched
	if sc.deficit == nil {
		p.newFrame()
	}
	// The first thunk of a frame runs; later ones while they fit.
	ok := sc.jobs == 0 || sc.spent+sc.est[sid] <= agentBudget
	if ok && sc.deficit[sid] < 0 {
		// Over its share: it waits while a session with credit waits.
		for id := range sc.last {
			if id != sid && sc.deficit[id] > 0 {
				ok = false
				break
			}
		}
	}
	if !ok {
		sc.waiting[sid] = true
		sc.mu.Lock()
		sc.stats.Deferred++
		sc.mu.Unlock()
	}
	return ok
}

// charge records a thunk's cost against its session.
func (p *Plugin) charge(sid uint32, d time.Duration) {
	sc := &p.sched
	sc.spent += d
	sc.jobs++
	sc.deficit[sid] = max(sc.deficit[sid]-d, -agentBudget)
	// The estimate is a decaying peak, not a mean: after a slow call the
	// session's next calls are admitted only where a call as slow fits,
	// and the estimate falls back by an eighth per call.
	sc.est[sid] = max(d, sc.est[sid]-sc.est[sid]/8)
}

// trackWorkspace records ownership only after creation succeeded. A kick
// can race an in-flight create, so the caller must discard an unclaimed world.
func (p *Plugin) trackWorkspace(s *session, name string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if s.closed {
		return errorf(core.CodeDenied, "session closed during workspace creation")
	}
	s.workspaces = append(s.workspaces, name)
	if s.used == nil {
		s.used = make(map[string]time.Time)
	}
	s.used[name] = p.now()
	s.expired = slices.DeleteFunc(s.expired, func(n string) bool { return n == name })
	return nil
}

// Caller holds Plugin.mu.
func (s *session) forgetWorkspace(name string) {
	s.workspaces = slices.DeleteFunc(s.workspaces, func(n string) bool { return n == name })
	delete(s.used, name)
}

// touchWorld renews only the owner's idle clock and consumes a pending
// expiry notice once. Names reused in another session have their own clock.
func (p *Plugin) touchWorld(s *session, world string) error {
	if world == "" {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if i := slices.Index(s.expired, world); i >= 0 {
		s.expired = slices.Delete(s.expired, i, i+1)
		return errorf(core.CodeNotFound, "workspace %s was discarded after %v idle; create it again", world, workspaceTTL)
	}
	if _, ok := s.used[world]; ok {
		s.used[world] = p.now()
	}
	return nil
}

type retiredWorkspace struct {
	name  string
	owner uint32
}

// expireWorkspaces discards all idle workspaces in a single sweep.
func (p *Plugin) expireWorkspaces() {
	now := p.now()
	var gone []retiredWorkspace
	p.mu.Lock()
	for _, s := range p.sessions {
		s.workspaces = slices.DeleteFunc(s.workspaces, func(name string) bool {
			if now.Sub(s.used[name]) < workspaceTTL {
				return false
			}
			gone = append(gone, retiredWorkspace{name, s.id})
			delete(s.used, name)
			// Limit notices for clients that continually use fresh names.
			if len(s.expired) >= p.limits.MaxWorkspaces && len(s.expired) > 0 {
				s.expired = slices.Delete(s.expired, 0, 1)
			}
			s.expired = append(s.expired, name)
			return true
		})
	}
	p.mu.Unlock()
	p.retireWorkspaces(gone)
}

// Clean up at the next safe point. Never destroy a replacement owned by
// another session if a queued cleanup outlives the original world.
func (p *Plugin) retireWorkspaces(gone []retiredWorkspace) {
	if len(gone) == 0 || p.app == nil {
		return
	}
	p.post("discard workspaces", func() {
		for _, old := range gone {
			w, ok := p.app.World(old.name)
			if !ok {
				continue
			}
			if state, ok := w.Resource[*worldState](); ok && state.owner == old.owner {
				if err := p.app.DestroyWorld(w); err != nil {
					p.log.Warn("agentapi: discard workspace", "world", old.name, "err", err)
				}
			}
		}
	})
}

// post runs fn on the App goroutine at the next safe point. It never waits.
func (p *Plugin) post(task string, fn func()) {
	post := func() bool {
		err := p.app.Post(fn)
		select {
		case p.wake <- struct{}{}:
		default:
		}
		// Shutdown destroys all worlds. Only a full queue needs a retry.
		return !errors.Is(err, core.ErrDoQueueFull)
	}
	if post() {
		return
	}
	// Never wait in the connection or on the App goroutine. A task belongs
	// to the plugin and stops on shutdown even if frames stop advancing.
	_ = p.group.Go(task, func(ctx context.Context) error {
		retry := time.NewTicker(10 * time.Millisecond)
		defer retry.Stop()
		for {
			select {
			case <-ctx.Done():
				return nil
			case <-retry.C:
				if post() {
					return nil
				}
			}
		}
	})
}

// forkQuota refuses, before anything is allocated, a fork whose copy
// would take s past its workspace memory quota. size is the estimated
// bytes of the copy (the source world's serialized size); held is what
// s's workspaces hold now.
func (p *Plugin) forkQuota(size, held int64) error {
	quota := p.wsQuota
	if quota == 0 {
		quota = defaultWorkspaceQuota
	}
	if size+held > quota {
		return errorf(core.CodeQuota, "the fork would hold %d MiB; the workspace quota is %d MiB (%d MiB in use): discard a workspace or fork a smaller scene",
			(size+held)>>20, quota>>20, held>>20)
	}
	return nil
}
