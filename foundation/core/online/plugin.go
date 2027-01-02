package online

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"sync"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/saves"
)

// DefaultRetry is how often achievements are sent unless Config says so.
const DefaultRetry = time.Minute

// writeEvery is the least time between two writes of achievements.
const writeEvery = 5 * time.Second

// Config names the services of a game. Each is optional. Without them the
// game keeps its saves and achievements on the computer.
type Config struct {
	Cloud        SaveCloud
	Service      AchievementService
	Achievements []Definition
	// Retry is the least time between two reports of achievements, also
	// after a failed one. Zero means DefaultRetry.
	Retry time.Duration
}

// State is how the connection is doing, for a small sign in the game.
type State uint8

// The states.
const (
	Off     State = iota // the game has no service
	Ready                // the last call worked, or none was made yet
	Working              // a call is running
	Offline              // no connection or nobody signed in; the game goes on without
	Failed               // another error
)

// String returns the state's name.
func (s State) String() string {
	return [...]string{"off", "ready", "working", "offline", "failed"}[s]
}

// Status is the state of the services and the error behind Offline or Failed.
type Status struct {
	State State
	Err   error
}

// Plugin syncs saves and sends achievements beside the frame loop. It needs
// [saves.Plugin] and is a resource of the app.
type Plugin struct {
	core.BasePlugin
	cfg          Config
	saves        *saves.Plugin
	syncer       *Syncer
	achievements *Achievements
	queue        *saves.Queue
	writing      bool   // achievements to disk
	sending      bool   // achievements to the service
	sentTo       string // the account last reported to since the start
	nextWrite    time.Time
	nextSend     time.Time

	mu     sync.Mutex
	status Status
}

// NewPlugin returns the plugin.
func NewPlugin(cfg Config) *Plugin { return &Plugin{cfg: cfg} }

// ID implements [core.Plugin].
func (*Plugin) ID() string { return "online" }

// Requires implements [core.Plugin].
func (*Plugin) Requires() []core.Capability { return []core.Capability{saves.Capability} }

// Build implements [core.Plugin].
func (p *Plugin) Build(app *core.App) error {
	app.SetResource(p)
	return app.AddSystem(core.Update, core.System{Name: "online.achievements", Run: func(*core.SystemCtx) { p.update() }})
}

// Init implements [core.Plugin].
func (p *Plugin) Init(app *core.App) error {
	if p.cfg.Retry <= 0 {
		p.cfg.Retry = DefaultRetry
	}
	if p.cfg.Cloud != nil || p.cfg.Service != nil {
		p.status.State = Ready
	}
	p.saves = app.MustResource[*saves.Plugin]()
	store := p.saves.Store()
	var err error
	if p.queue, err = saves.NewQueue(app, "online"); err != nil {
		return err
	}
	if p.cfg.Cloud != nil {
		if p.syncer, err = NewSyncer(store, p.cfg.Cloud); err != nil {
			return err
		}
	}
	p.achievements, err = OpenAchievements(filepath.Join(store.Dir(), "achievements"), p.cfg.Achievements, nil)
	return err
}

// Achievements returns the player's achievements.
func (p *Plugin) Achievements() *Achievements { return p.achievements }

// Status returns how the services are doing.
func (p *Plugin) Status() Status {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.status
}

func (p *Plugin) setStatus(s Status) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.status = s
}

// update writes changed achievements and sends them now and then.
func (p *Plugin) update() {
	now := time.Now()
	if !p.writing && p.achievements.dirty() && !now.Before(p.nextWrite) {
		p.writing = p.flush(func(err error) {
			p.writing, p.nextWrite = false, time.Now().Add(writeEvery)
			if err != nil {
				slog.Warn("could not save achievements", "error", err)
			}
		}) == nil
	}
	if p.cfg.Service == nil || p.sending || now.Before(p.nextSend) {
		return
	}
	account := p.cfg.Service.Account()
	if account == p.sentTo && !p.achievements.Pending() {
		return
	}
	p.sending = p.queue.Do(func(ctx context.Context) error {
		return p.call(func() error { return p.achievements.Send(ctx, p.cfg.Service) })
	}, func(err error) {
		p.sending, p.nextSend = false, time.Now().Add(p.cfg.Retry)
		if err == nil {
			p.sentTo = account
		}
	}) == nil
}

func (p *Plugin) flush(done func(error)) error {
	return p.saves.Do(func(*saves.Store) error { return p.achievements.Flush() }, done)
}

// call runs f and keeps the status.
func (p *Plugin) call(f func() error) error {
	p.setStatus(Status{State: Working})
	err := f()
	switch {
	case err == nil || errors.Is(err, context.Canceled):
		p.setStatus(Status{State: Ready})
	case errors.Is(err, ErrOffline) || errors.Is(err, context.DeadlineExceeded):
		p.setStatus(Status{Offline, err})
	default:
		p.setStatus(Status{Failed, err})
	}
	return err
}

// Sync syncs the saves, beside the frame loop, and calls done with the result
// in a later frame. Call it when the game starts, before the player picks a
// save, and after saving. cancel stops it: done then gets
// [context.Canceled], and no save is left half written.
func (p *Plugin) Sync(done func(Report, error)) (cancel func()) {
	var r Report
	return p.Do(func(ctx context.Context, s *Syncer) error {
		var err error
		r, err = s.Sync(ctx)
		return err
	}, func(err error) { done(r, err) })
}

// Do runs work on the syncer beside the frame loop and then done in a later
// frame, for answers to conflicts and for deleting. It gives [ErrOff] without
// a cloud. Nothing is called any more once the app shuts down.
func (p *Plugin) Do(work func(context.Context, *Syncer) error, done func(error)) (cancel func()) {
	ctx, cancel := context.WithCancel(context.Background())
	err := p.queue.Do(func(app context.Context) error {
		defer cancel()
		defer context.AfterFunc(app, cancel)()
		if p.syncer == nil {
			return ErrOff
		}
		return p.call(func() error { return work(ctx, p.syncer) })
	}, done)
	if err != nil {
		cancel()
	}
	return cancel
}

// Drain implements [core.Drainer]. Achievements are written with the last
// saves. Calls to the services are cancelled instead: the next start goes on.
func (p *Plugin) Drain(ctx context.Context, _ *core.App) error { return p.flush(nil) }

// Shutdown implements [core.Plugin].
func (p *Plugin) Shutdown(*core.App) error { return p.achievements.Close() }
