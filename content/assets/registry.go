package assets

import (
	"container/heap"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// loadKey identifies one load: the GUID and the source epoch of that GUID.
// A hot reload bumps the epoch, so a reload never joins a load of stale
// bytes, and a remembered failure is forgotten once the file changes.
type loadKey struct {
	guid  assets.GUID
	epoch uint64
}

// slot holds one asset. Fields are guarded by Registry.mu.
type slot struct {
	gen     uint32
	guid    assets.GUID
	kind    assets.Kind // expected kind; KindInvalid accepts any
	state   assets.State
	asset   assets.Asset
	rev     uint32
	err     error
	holders map[assets.ScopeID]int
	load    *ticket[loadKey, assets.Asset] // in flight, or nil
	loadKey loadKey
	ready   chan struct{} // closed when the first load ends
	live    bool
	retry   *retrySet // rejected reloads to retry when any member changes
}

type scope struct {
	name  string
	holds map[uint32]int // slot -> holds including at most one automatic dependency hold
	auto  map[uint32]bool
}

type completion struct {
	slot uint32
	gen  uint32
	key  loadKey
	t    *ticket[loadKey, assets.Asset]
}

// job is one queued load for the loader tasks.
type job struct {
	ctx    context.Context
	key    loadKey
	prio   int
	seq    uint64
	finish func(assets.Asset, error)
}

type jobQueue []*job

func (q jobQueue) Len() int { return len(q) }
func (q jobQueue) Less(i, j int) bool {
	if q[i].prio != q[j].prio {
		return q[i].prio > q[j].prio
	}
	return q[i].seq < q[j].seq
}
func (q jobQueue) Swap(i, j int) { q[i], q[j] = q[j], q[i] }
func (q *jobQueue) Push(x any)   { *q = append(*q, x.(*job)) }
func (q *jobQueue) Pop() any {
	old := *q
	j := old[len(old)-1]
	*q = old[:len(old)-1]
	return j
}

// RegistryConfig configures a [Registry].
type RegistryConfig struct {
	// Source supplies baked bytes. Required.
	Source Source
	// Limits for decoding; zero means [assets.DefaultLimits].
	Limits assets.Limits
	// Loaders is the number of loader tasks; zero means 4.
	Loaders int
	// FailureTTL is how long a failed load is remembered before a request
	// tries again (§5.8); zero means 2 s, negative turns it off.
	FailureTTL time.Duration
	// DecompressTextures decodes block-compressed textures (BC, ETC2, EAC,
	// ASTC) to RGBA8 at load, for a device without their sampling
	// (decision 0003's fallback).
	DecompressTextures bool
	// MinMipEdge is the smallest top-mip edge that VRAM-budget mip dropping
	// keeps; zero means 64.
	MinMipEdge uint32
	// Log receives load failures; nil means slog.Default().
	Log *slog.Logger
}

// Registry implements [assets.Registry]. Create it with [NewRegistry],
// start its loader tasks with [Registry.Start], and call [Registry.Apply]
// once per frame at a point where no system reads assets (the plugin does
// this in PreUpdate).
type Registry struct {
	cfg  RegistryConfig
	lim  assets.Limits
	log  *slog.Logger
	vram VRAMAccount
	ph   *placeholders

	mu         sync.RWMutex
	closed     bool
	slots      []slot
	free       []uint32
	byGUID     map[assets.GUID]uint32
	scopes     map[assets.ScopeID]*scope
	nextScope  assets.ScopeID
	epochs     map[assets.GUID]uint64
	pending    int
	done       []completion          // finished loads waiting for Apply
	staged     map[uint32]completion // invalidations waiting on related candidates
	stageDirty bool
	events     []assets.Event
	subs       map[int]func(assets.Event)
	nextSub    int
	dispatch   []assets.Event       // Apply's scratch
	subsBuf    []func(assets.Event) // Apply's scratch
	opened     uint64               // Source.Open calls, for tests

	flight *flight[loadKey, assets.Asset]

	qmu  sync.Mutex
	q    jobQueue
	seq  uint64
	wake chan struct{}

	ctx       context.Context // shared by requests queued before and after Start
	cancel    context.CancelFunc
	stopGroup func() bool
}

var _ assets.Registry = (*Registry)(nil)

// NewRegistry returns a registry. Loads queue until Start.
func NewRegistry(cfg RegistryConfig) (*Registry, error) {
	if cfg.Source == nil {
		return nil, errors.New("assets: RegistryConfig.Source is nil")
	}
	if cfg.Limits == (assets.Limits{}) {
		cfg.Limits = assets.DefaultLimits()
	}
	if cfg.Loaders <= 0 {
		cfg.Loaders = 4
	}
	switch {
	case cfg.FailureTTL == 0:
		cfg.FailureTTL = 2 * time.Second
	case cfg.FailureTTL < 0:
		cfg.FailureTTL = 0
	}
	if cfg.MinMipEdge == 0 {
		cfg.MinMipEdge = 64
	}
	log := cfg.Log
	if log == nil {
		log = slog.Default()
	}
	ctx, cancel := context.WithCancel(context.Background())
	r := &Registry{
		cfg:    cfg,
		lim:    cfg.Limits,
		log:    log,
		ph:     newPlaceholders(),
		byGUID: map[assets.GUID]uint32{},
		staged: map[uint32]completion{},
		scopes: map[assets.ScopeID]*scope{},
		epochs: map[assets.GUID]uint64{},
		subs:   map[int]func(assets.Event){},
		flight: newFlight[loadKey, assets.Asset](cfg.FailureTTL),
		wake:   make(chan struct{}, cfg.Loaders),
		ctx:    ctx, cancel: cancel,
	}
	// Slot 0 is never used, so the zero Handle refers to nothing.
	r.slots = append(r.slots, slot{})
	return r, nil
}

// Start starts the loader tasks in g. Loads are cancelled when g is shut
// down.
func (r *Registry) Start(g *core.TaskGroup) error {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return assets.ErrClosed
	}
	if r.stopGroup != nil {
		r.mu.Unlock()
		return errors.New("assets: registry already started")
	}
	r.stopGroup = context.AfterFunc(g.Context(), r.Close)
	r.mu.Unlock()
	for i := range r.cfg.Loaders {
		if err := g.Go(fmt.Sprintf("loader-%d", i), r.loader); err != nil {
			r.Close()
			return err
		}
	}
	r.signal()
	return nil
}

// Close fails later requests with [assets.ErrClosed]. The loader tasks stop
// with their group.
func (r *Registry) Close() {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	r.closed = true
	if r.stopGroup != nil {
		r.stopGroup()
	}
	r.cancel()
	r.mu.Unlock()
	// No frame or loader is required to finish outstanding queued work.
	r.qmu.Lock()
	pending := r.q
	r.q = nil
	r.qmu.Unlock()
	for _, j := range pending {
		j.finish(nil, assets.ErrClosed)
	}
}

// VRAM returns the registry's VRAM account.
func (r *Registry) VRAM() *VRAMAccount { return &r.vram }

func (r *Registry) signal() {
	for range r.cfg.Loaders {
		select {
		case r.wake <- struct{}{}:
		default:
			return
		}
	}
}

// enqueue queues a load for the loader tasks.
func (r *Registry) enqueue(ctx context.Context, key loadKey, prio int, finish func(assets.Asset, error)) {
	r.qmu.Lock()
	if r.ctx.Err() != nil {
		r.qmu.Unlock()
		finish(nil, assets.ErrClosed)
		return
	}
	r.seq++
	heap.Push(&r.q, &job{ctx: ctx, key: key, prio: prio, seq: r.seq, finish: finish})
	r.qmu.Unlock()
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

func (r *Registry) pop() *job {
	r.qmu.Lock()
	defer r.qmu.Unlock()
	if len(r.q) == 0 {
		return nil
	}
	return heap.Pop(&r.q).(*job)
}

// loader is one loader task: it runs queued loads until its context ends.
func (r *Registry) loader(ctx context.Context) error {
	for {
		j := r.pop()
		if j == nil {
			select {
			case <-ctx.Done():
				return nil
			case <-r.ctx.Done():
				return nil
			case <-r.wake:
				continue
			}
		}
		if err := j.ctx.Err(); err != nil {
			j.finish(nil, err) // cancelled while queued
			continue
		}
		a, err := r.loadOne(j.ctx, j.key.guid)
		j.finish(a, err)
	}
}

// loadOne reads and decodes one asset.
func (r *Registry) loadOne(ctx context.Context, g assets.GUID) (assets.Asset, error) {
	r.mu.Lock()
	r.opened++
	r.mu.Unlock()
	b, err := r.cfg.Source.Open(ctx, g)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	got, a, err := assets.Decode(b, r.lim)
	if err != nil {
		return nil, fmt.Errorf("asset %s: %w", g, err)
	}
	if got != g {
		return nil, fmt.Errorf("%w: asset %s holds GUID %s", assets.ErrCorrupt, g, got)
	}
	if t, ok := a.(*assets.Texture); ok {
		if r.cfg.DecompressTextures && t.Format.Compressed() {
			if t, err = decompressTexture(t); err != nil {
				return nil, fmt.Errorf("asset %s: %w", g, err)
			}
		}
		a = r.vram.fitTexture(t, r.cfg.MinMipEdge)
	}
	return a, nil
}

// Load reads and decodes g without a slot or scope, sharing the load with
// any concurrent Load of the same GUID. It is cancelled only when every
// caller's ctx has ended. Tools and tests use it; the game uses Request.
func (r *Registry) Load(ctx context.Context, g assets.GUID) (assets.Asset, error) {
	r.mu.RLock()
	if r.closed {
		r.mu.RUnlock()
		return nil, assets.ErrClosed
	}
	key := loadKey{g, r.epochs[g]}
	parent := r.ctx
	r.mu.RUnlock()
	return r.flight.do(ctx, parent, key, func(lctx context.Context, finish func(assets.Asset, error)) {
		r.enqueue(lctx, key, 0, finish)
	})
}

// NewScope implements [assets.Registry].
func (r *Registry) NewScope(name string) (assets.ScopeID, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return 0, assets.ErrClosed
	}
	r.nextScope++
	r.scopes[r.nextScope] = &scope{name: name, holds: map[uint32]int{}, auto: map[uint32]bool{}}
	return r.nextScope, nil
}

// ReleaseScope implements [assets.Registry].
func (r *Registry) ReleaseScope(s assets.ScopeID) error {
	r.mu.Lock()
	sc, ok := r.scopes[s]
	if !ok {
		r.mu.Unlock()
		return fmt.Errorf("%w: %d", assets.ErrScope, s)
	}
	delete(r.scopes, s)
	var leave []*ticket[loadKey, assets.Asset]
	for i := range sc.holds {
		if t := r.dropHolderLocked(i, s, sc.holds[i]); t != nil {
			leave = append(leave, t)
		}
	}
	r.mu.Unlock()
	for _, t := range leave {
		t.leave()
	}
	return nil
}

// Request implements [assets.Registry].
func (r *Registry) Request(s assets.ScopeID, g assets.GUID, kind assets.Kind) (assets.Handle, error) {
	return r.RequestPriority(s, g, kind, 0)
}

// RequestPriority is Request with a load priority: queued loads with a
// higher priority start first (the streamer passes, say, negative
// distance). An asset already loading keeps its place.
func (r *Registry) RequestPriority(s assets.ScopeID, g assets.GUID, kind assets.Kind, prio int) (assets.Handle, error) {
	if g.IsZero() {
		return 0, fmt.Errorf("%w: zero GUID", assets.ErrNotFound)
	}
	r.mu.Lock()
	h, start, err := r.requestLocked(s, g, kind, prio)
	var deps []func()
	if err == nil && start == nil {
		sl := &r.slots[h.Slot()]
		if sl.asset != nil {
			deps = r.requestDepsLocked(sl, sl.asset)
		}
	}
	r.mu.Unlock()
	for _, load := range deps {
		load()
	}
	if start != nil {
		start()
	}
	return h, err
}

// requestLocked adds a hold and returns a function that starts the load,
// to be called after r.mu is released.
func (r *Registry) requestLocked(s assets.ScopeID, g assets.GUID, kind assets.Kind, prio int) (assets.Handle, func(), error) {
	if r.closed {
		return 0, nil, assets.ErrClosed
	}
	sc, ok := r.scopes[s]
	if !ok {
		return 0, nil, fmt.Errorf("%w: %d", assets.ErrScope, s)
	}
	i, ok := r.byGUID[g]
	if !ok {
		i = r.newSlotLocked(g, kind)
	}
	sl := &r.slots[i]
	if kind != assets.KindInvalid && sl.kind == assets.KindInvalid {
		sl.kind = kind
	}
	sl.holders[s]++
	sc.holds[i]++
	h := assets.MakeHandle(i, sl.gen)
	if sl.state != assets.StateUnloaded || sl.load != nil {
		return h, nil, nil
	}
	sl.state = assets.StatePending
	r.pending++
	return h, r.startLoadLocked(i, prio), nil
}

func (r *Registry) newSlotLocked(g assets.GUID, kind assets.Kind) uint32 {
	var i uint32
	if n := len(r.free); n > 0 {
		i = r.free[n-1]
		r.free = r.free[:n-1]
	} else {
		r.slots = append(r.slots, slot{})
		i = uint32(len(r.slots) - 1)
	}
	sl := &r.slots[i]
	*sl = slot{gen: sl.gen + 1, guid: g, kind: kind, holders: map[assets.ScopeID]int{}, ready: make(chan struct{}), live: true}
	if sl.gen == 0 {
		sl.gen = 1
	}
	r.byGUID[g] = i
	return i
}

// startLoadLocked marks slot i as loading at the GUID's current epoch and
// returns the function that joins the flight, to run unlocked.
func (r *Registry) startLoadLocked(i uint32, prio int) func() {
	sl := &r.slots[i]
	key := loadKey{sl.guid, r.epochs[sl.guid]}
	sl.loadKey = key
	gen := sl.gen
	// A placeholder ticket marks the slot busy until join returns.
	sl.load = &ticket[loadKey, assets.Asset]{left: true, c: &call[assets.Asset]{done: make(chan struct{})}}
	parent := r.ctx
	return func() {
		t := r.flight.join(parent, key, func(ctx context.Context, finish func(assets.Asset, error)) {
			r.enqueue(ctx, key, prio, finish)
		})
		r.mu.Lock()
		cur := &r.slots[i]
		if !cur.live || cur.gen != gen || cur.loadKey != key {
			r.mu.Unlock()
			t.leave() // released or superseded meanwhile
			return
		}
		cur.load = t
		r.mu.Unlock()
		r.watchTicket(i, gen, key, t)
	}
}

// watchTicket queues the completion for Apply once t's load ends. The
// loader task that finishes the load queues it; the frame never waits.
func (r *Registry) watchTicket(i, gen uint32, key loadKey, t *ticket[loadKey, assets.Asset]) {
	t.notify(func() {
		r.mu.Lock()
		r.done = append(r.done, completion{slot: i, gen: gen, key: key, t: t})
		r.mu.Unlock()
	})
}

// dropHolderLocked removes n holds of scope s on slot i. It returns the
// slot's ticket to leave (unlocked) if the slot was freed while loading.
func (r *Registry) dropHolderLocked(i uint32, s assets.ScopeID, n int) *ticket[loadKey, assets.Asset] {
	sl := &r.slots[i]
	if !sl.live {
		return nil
	}
	sl.holders[s] -= n
	if sl.holders[s] <= 0 {
		delete(sl.holders, s)
	}
	if len(sl.holders) > 0 {
		return nil
	}
	t := sl.load
	if sl.state == assets.StatePending {
		r.pending--
	}
	if sl.state != assets.StateUnloaded {
		r.events = append(r.events, assets.Event{Type: assets.EventUnloaded, Handle: assets.MakeHandle(i, sl.gen),
			GUID: sl.guid, Kind: r.kindOf(sl), Revision: sl.rev})
	}
	select {
	case <-sl.ready:
	default:
		close(sl.ready)
	}
	if _, ok := r.staged[i]; ok {
		delete(r.staged, i)
		r.stageDirty = true
	}
	delete(r.byGUID, sl.guid)
	*sl = slot{gen: sl.gen}
	r.free = append(r.free, i)
	return t
}

func (r *Registry) kindOf(sl *slot) assets.Kind {
	if sl.asset != nil {
		return sl.asset.Kind()
	}
	return sl.kind
}

// Release implements [assets.Registry].
func (r *Registry) Release(s assets.ScopeID, h assets.Handle) error {
	r.mu.Lock()
	sc, ok := r.scopes[s]
	if !ok {
		r.mu.Unlock()
		return fmt.Errorf("%w: %d", assets.ErrScope, s)
	}
	i := h.Slot()
	if sl := r.slotLocked(h); sl == nil || sc.holds[i] == 0 || (sc.holds[i] == 1 && sc.auto[i]) {
		r.mu.Unlock()
		return fmt.Errorf("%w: scope %d does not hold handle %#x", assets.ErrScope, s, uint64(h))
	}
	sc.holds[i]--
	if sc.holds[i] == 0 {
		delete(sc.holds, i)
	}
	t := r.dropHolderLocked(i, s, 1)
	leave := r.pruneDepsLocked(s)
	r.mu.Unlock()
	for _, ticket := range leave {
		ticket.leave()
	}
	if t != nil {
		t.leave()
	}
	return nil
}

func (r *Registry) slotLocked(h assets.Handle) *slot {
	i := h.Slot()
	if i == 0 || int(i) >= len(r.slots) {
		return nil
	}
	sl := &r.slots[i]
	if !sl.live || sl.gen != h.Gen() {
		return nil
	}
	return sl
}

// Wait implements [assets.Registry].
func (r *Registry) Wait(ctx context.Context, h assets.Handle) error {
	r.mu.RLock()
	sl := r.slotLocked(h)
	if sl == nil {
		r.mu.RUnlock()
		return fmt.Errorf("%w: handle %#x", assets.ErrNotFound, uint64(h))
	}
	ready := sl.ready
	r.mu.RUnlock()
	select {
	case <-ready:
	case <-r.ctx.Done():
		return assets.ErrClosed
	case <-ctx.Done():
		return ctx.Err()
	}
	st := r.Status(h)
	if st.State == assets.StateUnloaded {
		return fmt.Errorf("%w: handle %#x was released", assets.ErrNotFound, uint64(h))
	}
	if st.State == assets.StateFailed {
		return st.Err
	}
	return nil
}

// Status implements [assets.Registry].
func (r *Registry) Status(h assets.Handle) assets.Status {
	r.mu.RLock()
	defer r.mu.RUnlock()
	sl := r.slotLocked(h)
	if sl == nil {
		return assets.Status{}
	}
	return assets.Status{State: sl.state, GUID: sl.guid, Kind: r.kindOf(sl), Revision: sl.rev, Err: sl.err}
}

// Lookup implements [assets.Registry].
func (r *Registry) Lookup(g assets.GUID) (assets.Handle, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	i, ok := r.byGUID[g]
	if !ok {
		return 0, false
	}
	return assets.MakeHandle(i, r.slots[i].gen), true
}

// Pending implements [assets.Registry].
func (r *Registry) Pending() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.pending
}

// Get implements [assets.Registry].
func (r *Registry) Get(h assets.Handle) (assets.Asset, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	sl := r.slotLocked(h)
	if sl == nil {
		return r.ph.of(assets.KindBlob), false
	}
	if sl.asset == nil {
		return r.ph.of(sl.kind), false
	}
	return sl.asset, sl.state == assets.StateReady
}

func get[T assets.Asset](r *Registry, h assets.Handle, ph T) (T, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	sl := r.slotLocked(h)
	if sl == nil || sl.asset == nil {
		return ph, false
	}
	if a, ok := sl.asset.(T); ok {
		return a, true
	}
	return ph, false
}

// Mesh implements [assets.Registry].
func (r *Registry) Mesh(h assets.Handle) (*assets.Mesh, bool) { return get(r, h, &r.ph.mesh) }

// Texture implements [assets.Registry].
func (r *Registry) Texture(h assets.Handle) (*assets.Texture, bool) {
	return get(r, h, &r.ph.texture)
}

// Material implements [assets.Registry].
func (r *Registry) Material(h assets.Handle) (*assets.Material, bool) {
	return get(r, h, &r.ph.material)
}

// Shader implements [assets.Registry].
func (r *Registry) Shader(h assets.Handle) (*assets.Shader, bool) { return get(r, h, &r.ph.shader) }

// Model implements [assets.Registry].
func (r *Registry) Model(h assets.Handle) (*assets.Model, bool) { return get(r, h, &r.ph.model) }

// Subscribe implements [assets.Registry].
func (r *Registry) Subscribe(fn func(assets.Event)) (cancel func()) {
	r.mu.Lock()
	r.nextSub++
	id := r.nextSub
	r.subs[id] = fn
	r.mu.Unlock()
	return func() {
		r.mu.Lock()
		delete(r.subs, id)
		r.mu.Unlock()
	}
}

// Invalidate tells the registry that the baked bytes of guids changed. A
// loaded or loading slot of each is reloaded at once; until the reload
// lands, the slot keeps its last good contents. Safe from any goroutine;
// the watcher calls it.
func (r *Registry) Invalidate(guids []assets.GUID) {
	var starts []func()
	var leave []*ticket[loadKey, assets.Asset]
	r.mu.Lock()
	for _, g := range r.retryLocked(guids) {
		old := r.epochs[g]
		r.epochs[g] = old + 1
		r.flight.forget(loadKey{g, old})
		i, ok := r.byGUID[g]
		if !ok {
			continue
		}
		sl := &r.slots[i]
		if sl.load != nil {
			leave = append(leave, sl.load)
		}
		starts = append(starts, r.startLoadLocked(i, 1))
		r.staged[i] = completion{}
	}
	r.mu.Unlock()
	for _, t := range leave {
		t.leave()
	}
	for _, s := range starts {
		s()
	}
}

// Apply swaps finished loads into their slots, requests their dependencies
// and delivers events to subscribers, all on the calling goroutine. The
// plugin calls it in PreUpdate. It runs for at most budget when budget is
// positive, except that a related reload group finishes together. Loads
// left over wait for the next frame.
func (r *Registry) Apply(budget time.Duration) int {
	var start time.Time
	if budget > 0 {
		start = time.Now()
	}
	var starts []func()
	r.mu.Lock()
	n, consumed := 0, 0
	for consumed < len(r.done) {
		c := r.done[consumed]
		consumed++
		sl := &r.slots[c.slot]
		if !sl.live || sl.gen != c.gen || sl.loadKey != c.key || sl.load != c.t {
			continue
		}
		if _, ok := r.staged[c.slot]; ok {
			r.staged[c.slot] = c
			r.stageDirty = true
			continue
		}
		starts = append(starts, r.applyLocked(c, nil)...)
		n++
		if budget > 0 && time.Since(start) >= budget {
			break
		}
	}
	var leave []*ticket[loadKey, assets.Asset]
	if r.stageDirty && (n == 0 || budget <= 0 || time.Since(start) < budget) {
		applied, loads, cancel := r.publishLocked(start, budget)
		n += applied
		starts = append(starts, loads...)
		leave = cancel
	}
	rest := copy(r.done, r.done[consumed:])
	clear(r.done[rest:])
	r.done = r.done[:rest]
	r.dispatch = append(r.dispatch[:0], r.events...)
	clear(r.events)
	r.events = r.events[:0]
	r.subsBuf = r.subsBuf[:0]
	if len(r.dispatch) > 0 { // a steady frame has no events and allocates nothing
		for _, id := range sortedKeys(r.subs) {
			r.subsBuf = append(r.subsBuf, r.subs[id])
		}
	}
	r.mu.Unlock()
	for _, t := range leave {
		t.leave()
	}
	for _, s := range starts {
		s()
	}
	for _, ev := range r.dispatch {
		for _, fn := range r.subsBuf {
			fn(ev)
		}
	}
	clear(r.dispatch)
	return n
}

func sortedKeys(m map[int]func(assets.Event)) []int {
	keys := make([]int, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// applyLocked applies one finished load and returns the loads to start for
// its dependencies.
func (r *Registry) applyLocked(c completion, groupErr error) []func() {
	sl := &r.slots[c.slot]
	a, err := r.resultLocked(c)
	if err == nil {
		err = groupErr
	}
	c.t.leave()
	sl.load = nil
	h := assets.MakeHandle(c.slot, sl.gen)
	first := sl.state == assets.StatePending
	if first {
		r.pending--
		close(sl.ready)
	}
	ev := assets.Event{Handle: h, GUID: sl.guid}
	switch {
	case err != nil && first:
		sl.state, sl.err = assets.StateFailed, err
		ev.Type, ev.Err = assets.EventFailed, err
		r.log.Error("assets: load failed; using the placeholder", "guid", sl.guid, "err", err)
	case err != nil:
		sl.err = err
		ev.Type, ev.Err = assets.EventReloadFailed, err
		r.log.Error("assets: reload failed; keeping the last good version", "guid", sl.guid, "err", err)
	default:
		wasFailed := sl.state == assets.StateFailed
		sl.asset, sl.err, sl.state = a, nil, assets.StateReady
		sl.rev++
		ev.Type = assets.EventReloaded
		if first || (wasFailed && sl.rev == 1) {
			ev.Type = assets.EventLoaded
		}
	}
	ev.Kind, ev.Revision = r.kindOf(sl), sl.rev
	r.events = append(r.events, ev)
	if err != nil {
		return nil
	}
	return r.requestDepsLocked(sl, a)
}

// requestDepsLocked requests a's dependencies into every scope that holds
// its slot.
func (r *Registry) requestDepsLocked(sl *slot, a assets.Asset) []func() {
	deps, kind := dependencies(a)
	if len(deps) == 0 {
		return nil
	}
	var starts []func()
	scopes := make([]assets.ScopeID, 0, len(sl.holders))
	for s := range sl.holders {
		scopes = append(scopes, s)
	}
	slices.Sort(scopes)
	for _, s := range scopes {
		sc := r.scopes[s]
		for _, g := range deps {
			if i, ok := r.byGUID[g]; ok && sc.auto[i] {
				continue
			}
			h, load, err := r.requestLocked(s, g, kind, 0)
			if err != nil {
				continue
			}
			sc.auto[h.Slot()] = true
			if load != nil {
				starts = append(starts, load)
			} else if child := &r.slots[h.Slot()]; child.asset != nil {
				starts = append(starts, r.requestDepsLocked(child, child.asset)...)
			}
		}
	}
	return starts
}
