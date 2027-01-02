package assets

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/texcodec"
)

// --- helpers ---

func newGroup(t *testing.T) *core.TaskGroup {
	t.Helper()
	g := core.NewTaskGroup(context.Background(), "test", func(e *core.TaskError) { t.Errorf("task failed: %v", e) })
	t.Cleanup(func() {
		if err := g.Shutdown(5 * time.Second); err != nil {
			t.Errorf("shutdown: %v", err)
		}
	})
	return g
}

func newReg(t *testing.T, src Source, mod func(*RegistryConfig)) *Registry {
	t.Helper()
	cfg := RegistryConfig{Source: src, Loaders: 2, Log: slog.New(slog.DiscardHandler)}
	if mod != nil {
		mod(&cfg)
	}
	r, err := NewRegistry(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Start(newGroup(t)); err != nil {
		t.Fatal(err)
	}
	return r
}

// The registry and flight tests run inside a synctest bubble (Q4): the
// clock is virtual, so a failure TTL or a context deadline costs nothing,
// synctest.Wait says when every loader task has done all it can, and the
// bubble fails the test if a loader goroutine outlives its group.

// pump calls Apply, as the frame does, until cond holds. It must run in a
// bubble: each round waits until the loader tasks are idle or blocked.
func pump(t *testing.T, r *Registry, cond func() bool) {
	t.Helper()
	for range 100 {
		synctest.Wait()
		r.Apply(0)
		if cond() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("condition not reached in 100 frames")
}

func meshBytes(g assets.GUID, x float32) []byte {
	m := placeholderCube()
	m.Name = "mesh"
	m.Vertices = bytes.Clone(m.Vertices)
	binary.LittleEndian.PutUint32(m.Vertices, math.Float32bits(x))
	return assets.EncodeMesh(g, &m)
}

// gateSource blocks every Open until its gate closes or ctx ends, and
// counts opens and cancellations.
type gateSource struct {
	inner     Source
	gate      chan struct{}
	opens     atomic.Int32
	cancelled atomic.Int32
	entered   chan assets.GUID
}

func newGate(inner Source) *gateSource {
	return &gateSource{inner: inner, gate: make(chan struct{}), entered: make(chan assets.GUID, 64)}
}

func (s *gateSource) Open(ctx context.Context, g assets.GUID) ([]byte, error) {
	s.opens.Add(1)
	s.entered <- g
	select {
	case <-s.gate:
		return s.inner.Open(ctx, g)
	case <-ctx.Done():
		s.cancelled.Add(1)
		return nil, ctx.Err()
	}
}

// --- flight ---

func TestFlightSharesOneLoad(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFlight[string, int](time.Second)
		release := make(chan struct{})
		var starts atomic.Int32
		g := newGroup(t)
		start := func(ctx context.Context, finish func(int, error)) {
			starts.Add(1)
			_ = g.Go("load", func(context.Context) error { <-release; finish(42, nil); return nil })
		}
		var wg sync.WaitGroup
		results := make(chan int, 8)
		for range 8 {
			wg.Add(1)
			_ = g.Go("waiter", func(ctx context.Context) error {
				defer wg.Done()
				v, err := f.do(ctx, context.Background(), "k", start)
				if err != nil {
					return err
				}
				results <- v
				return nil
			})
		}
		// Every waiter has joined once the bubble is idle.
		synctest.Wait()
		if n := waiters(f, "k"); n != 8 {
			t.Fatalf("%d waiters on the load, want 8", n)
		}
		close(release)
		wg.Wait()
		close(results)
		for v := range results {
			if v != 42 {
				t.Errorf("got %d", v)
			}
		}
		if starts.Load() != 1 {
			t.Errorf("%d loads started for one key, want 1", starts.Load())
		}
	})
}

func waiters[K comparable, V any](f *flight[K, V], k K) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	if c, ok := f.calls[k]; ok {
		return c.waiters
	}
	return 0
}

func TestFlightCancelledOnlyWhenEveryWaiterLeaves(t *testing.T) {
	f := newFlight[string, int](time.Second)
	var loadCtx context.Context
	start := func(ctx context.Context, finish func(int, error)) { loadCtx = ctx }
	a := f.join(context.Background(), "k", start)
	b := f.join(context.Background(), "k", start)
	a.leave()
	if loadCtx.Err() != nil {
		t.Fatal("load cancelled while a waiter remains")
	}
	a.leave() // twice is a no-op
	b.leave()
	if loadCtx.Err() == nil {
		t.Fatal("load not cancelled after every waiter left")
	}
	// A new join starts a fresh load.
	var n int
	f.join(context.Background(), "k", func(context.Context, func(int, error)) { n++ })
	if n != 1 {
		t.Error("no fresh load after cancellation")
	}
}

// TestFlightWaitersLeaveByDeadline: waiters whose contexts time out leave
// the load one by one; it runs on while anyone waits, and the last one to
// leave cancels it. The deadlines are virtual time.
func TestFlightWaitersLeaveByDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFlight[string, int](time.Second)
		g := newGroup(t)
		ctxs := make(chan context.Context, 1)
		cancelled := make(chan struct{})
		start := func(ctx context.Context, finish func(int, error)) {
			ctxs <- ctx
			_ = g.Go("load", func(context.Context) error {
				<-ctx.Done() // never finishes on its own
				close(cancelled)
				finish(0, ctx.Err())
				return nil
			})
		}
		errs := make(chan error, 3)
		for i := range 3 {
			_ = g.Go("waiter", func(context.Context) error {
				ctx, cancel := context.WithTimeout(context.Background(), time.Duration(i+1)*time.Second)
				defer cancel()
				_, err := f.do(ctx, context.Background(), "k", start)
				errs <- err
				return nil
			})
		}
		synctest.Wait()
		loadCtx := <-ctxs
		for left := range 3 {
			if n := waiters(f, "k"); n != 3-left {
				t.Fatalf("after %d s: %d waiters, want %d", left, n, 3-left)
			}
			if loadCtx.Err() != nil {
				t.Fatalf("after %d s the load was cancelled with %d waiters left", left, 3-left)
			}
			time.Sleep(time.Second)
			synctest.Wait()
			if err := <-errs; !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("waiter %d: %v", left, err)
			}
		}
		<-cancelled
		if f.inFlight() != 0 {
			t.Error("the cancelled load is still in flight")
		}
		// A cancelled load is not remembered as a failure: the next
		// request starts afresh.
		var n int
		f.join(context.Background(), "k", func(context.Context, func(int, error)) { n++ }).leave()
		if n != 1 {
			t.Error("no fresh load after the last waiter left")
		}
	})
}

// TestFlightRemembersFailures: a failure is served from memory for the
// failure TTL (no retry storm) and retried once it expires.
func TestFlightRemembersFailures(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const ttl = 2 * time.Second
		f := newFlight[string, int](ttl)
		boom := errors.New("missing file")
		var starts int
		start := func(_ context.Context, finish func(int, error)) { starts++; finish(0, boom) }
		for range 5 {
			_, err := f.do(context.Background(), context.Background(), "k", start)
			if !errors.Is(err, boom) {
				t.Fatalf("err %v", err)
			}
		}
		if starts != 1 {
			t.Errorf("%d loads within the failure TTL, want 1 (retry storm)", starts)
		}
		time.Sleep(ttl - time.Nanosecond)
		_, _ = f.do(context.Background(), context.Background(), "k", start)
		if starts != 1 {
			t.Errorf("retried %v into a %v TTL", ttl-time.Nanosecond, ttl)
		}
		time.Sleep(time.Nanosecond)
		_, _ = f.do(context.Background(), context.Background(), "k", start)
		if starts != 2 {
			t.Errorf("no retry once the TTL expired: %d loads", starts)
		}
		f.forget("k")
		_, _ = f.do(context.Background(), context.Background(), "k", start)
		if starts != 3 {
			t.Errorf("forget did not clear the failure: %d loads", starts)
		}
	})
}

// --- registry ---

func TestStreamingLoad(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src := NewMemSource()
		g := assets.NewGUID()
		_ = src.Put(meshBytes(g, 7))
		gate := newGate(src)
		r := newReg(t, gate, nil)
		var evs []assets.Event
		r.Subscribe(func(e assets.Event) { evs = append(evs, e) })
		s, _ := r.NewScope("level")
		h, err := r.Request(s, g, assets.KindMesh)
		if err != nil {
			t.Fatal(err)
		}
		if st := r.Status(h); st.State != assets.StatePending {
			t.Fatalf("state %v right after Request", st.State)
		}
		if m, ok := r.Mesh(h); ok || m.Name != "placeholder" {
			t.Errorf("pending read gave %q, %v; want the placeholder", m.Name, ok)
		}
		if r.Pending() != 1 {
			t.Errorf("Pending %d", r.Pending())
		}
		close(gate.gate)
		pump(t, r, func() bool { return r.Status(h).State == assets.StateReady })
		m, ok := r.Mesh(h)
		if !ok || m.Position(0)[0] != 7 {
			t.Errorf("mesh %v %v", m.Position(0), ok)
		}
		if len(evs) != 1 || evs[0].Type != assets.EventLoaded || evs[0].Handle != h || evs[0].Revision != 1 {
			t.Errorf("events %+v", evs)
		}
		if r.Pending() != 0 {
			t.Errorf("Pending %d after load", r.Pending())
		}
		if err := r.Wait(context.Background(), h); err != nil {
			t.Errorf("Wait: %v", err)
		}
	})
}

// TestDuplicateLoadSuppression: two scopes requesting the same GUID and
// several tool loads share one read of the source.
func TestDuplicateLoadSuppression(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src := NewMemSource()
		g := assets.NewGUID()
		_ = src.Put(meshBytes(g, 1))
		gate := newGate(src)
		r := newReg(t, gate, nil)
		a, _ := r.NewScope("a")
		b, _ := r.NewScope("b")
		ha, _ := r.Request(a, g, assets.KindMesh)
		hb, _ := r.Request(b, g, assets.KindMesh)
		if ha != hb {
			t.Errorf("two handles %v %v for one GUID", ha, hb)
		}
		<-gate.entered
		tg := newGroup(t)
		var wg sync.WaitGroup
		for range 4 {
			wg.Add(1)
			_ = tg.Go("tool", func(ctx context.Context) error {
				defer wg.Done()
				_, err := r.Load(ctx, g)
				return err
			})
		}
		// Every tool load has joined the slot's load before it may finish.
		synctest.Wait()
		if n := waiters(r.flight, loadKey{g, 0}); n != 5 {
			t.Fatalf("%d waiters on the load, want 5 (the slot and four tools)", n)
		}
		close(gate.gate)
		wg.Wait()
		pump(t, r, func() bool { return r.Status(ha).State == assets.StateReady })
		if n := gate.opens.Load(); n != 1 {
			t.Errorf("%d reads of the source, want 1", n)
		}
	})
}

// TestScopeReleaseCancelsLoad: releasing the only scope that wants a load
// cancels it in the source, and the handle goes stale.
func TestScopeReleaseCancelsLoad(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src := NewMemSource()
		g := assets.NewGUID()
		_ = src.Put(meshBytes(g, 1))
		gate := newGate(src)
		r := newReg(t, gate, nil)
		a, _ := r.NewScope("a")
		b, _ := r.NewScope("b")
		h, _ := r.Request(a, g, assets.KindMesh)
		_, _ = r.Request(b, g, assets.KindMesh)
		<-gate.entered
		if err := r.ReleaseScope(a); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if gate.cancelled.Load() != 0 {
			t.Fatal("load cancelled while scope b still wants it")
		}
		if err := r.ReleaseScope(b); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if gate.cancelled.Load() != 1 {
			t.Fatal("load not cancelled after the last scope released it")
		}
		if st := r.Status(h); st.State != assets.StateUnloaded {
			t.Errorf("state %v after release", st.State)
		}
		if m, ok := r.Mesh(h); ok || m.Name != "placeholder" {
			t.Error("stale handle did not resolve to the placeholder")
		}
		if err := r.ReleaseScope(b); !errors.Is(err, assets.ErrScope) {
			t.Errorf("second release: %v", err)
		}
		if r.Pending() != 0 {
			t.Errorf("Pending %d", r.Pending())
		}
	})
}

// TestScopesShareAssets: an asset two scopes hold survives one release
// and is unloaded, with an event, after the other.
func TestScopesShareAssets(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src := NewMemSource()
		g := assets.NewGUID()
		_ = src.Put(meshBytes(g, 1))
		r := newReg(t, src, nil)
		var evs []assets.Event
		r.Subscribe(func(e assets.Event) { evs = append(evs, e) })
		game, _ := r.NewScope("game")
		sub, _ := r.NewScope("sub-scene")
		h, _ := r.Request(game, g, assets.KindMesh)
		_, _ = r.Request(sub, g, assets.KindMesh)
		pump(t, r, func() bool { return r.Status(h).State == assets.StateReady })
		_ = r.ReleaseScope(sub)
		r.Apply(0)
		if r.Status(h).State != assets.StateReady {
			t.Fatal("asset unloaded while the game scope holds it")
		}
		_ = r.Release(game, h)
		r.Apply(0)
		if r.Status(h).State != assets.StateUnloaded {
			t.Fatal("asset still loaded after every scope released it")
		}
		if last := evs[len(evs)-1]; last.Type != assets.EventUnloaded || last.Handle != h {
			t.Errorf("last event %+v", last)
		}
		// A new request gets a new handle with a new generation.
		h2, _ := r.Request(game, g, assets.KindMesh)
		if h2 == h || h2.Slot() != h.Slot() {
			t.Errorf("reused slot handle %v, old %v", h2, h)
		}
	})
}

// TestMissingAssetPlaceholder: a missing asset fails to the placeholder
// with not_found, and requests within the failure TTL do not retry.
func TestMissingAssetPlaceholder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src := NewMemSource()
		counting := newGate(src)
		close(counting.gate)
		r := newReg(t, counting, nil)
		s, _ := r.NewScope("s")
		g := assets.NewGUID()
		h, _ := r.Request(s, g, assets.KindTexture)
		pump(t, r, func() bool { return r.Status(h).State == assets.StateFailed })
		st := r.Status(h)
		if core.CodeOf(st.Err) != core.CodeNotFound || !errors.Is(st.Err, assets.ErrNotFound) {
			t.Errorf("error %v, code %q", st.Err, core.CodeOf(st.Err))
		}
		if tx, ok := r.Texture(h); ok || tx.Name != "placeholder" {
			t.Error("failed load did not resolve to the placeholder")
		}
		if err := r.Wait(context.Background(), h); !errors.Is(err, assets.ErrNotFound) {
			t.Errorf("Wait: %v", err)
		}
		_ = r.ReleaseScope(s)
		s2, _ := r.NewScope("again")
		h2, _ := r.Request(s2, g, assets.KindTexture)
		pump(t, r, func() bool { return r.Status(h2).State == assets.StateFailed })
		if n := counting.opens.Load(); n != 1 {
			t.Errorf("%d opens of a missing asset within the TTL, want 1", n)
		}
		// Once the failure TTL (2 s by default) has passed, a request
		// reads the source again, and finds the file that appeared.
		_ = src.Put(meshBytes(g, 4))
		_ = r.ReleaseScope(s2)
		time.Sleep(2 * time.Second)
		s3, _ := r.NewScope("later")
		h3, _ := r.Request(s3, g, assets.KindMesh)
		pump(t, r, func() bool { return r.Status(h3).State != assets.StatePending })
		if st := r.Status(h3); st.State != assets.StateReady || counting.opens.Load() != 2 {
			t.Errorf("after the TTL: %+v, %d opens; want ready after a second open", st, counting.opens.Load())
		}
	})
}

func TestWrongKindFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src := NewMemSource()
		g := assets.NewGUID()
		_ = src.Put(meshBytes(g, 1))
		r := newReg(t, src, nil)
		s, _ := r.NewScope("s")
		h, _ := r.Request(s, g, assets.KindTexture)
		pump(t, r, func() bool { return r.Status(h).State != assets.StatePending })
		if err := r.Status(h).Err; !errors.Is(err, assets.ErrKind) {
			t.Errorf("err %v", err)
		}
	})
}

// TestDependenciesFollow: a material's textures are requested into the
// scopes that hold the material.
func TestDependenciesFollow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src := NewMemSource()
		tg := assets.NewGUID()
		tex := newPlaceholders().texture
		_ = src.Put(assets.EncodeTexture(tg, &tex))
		mg := assets.NewGUID()
		m := assets.DefaultMaterial()
		m.Textures[assets.SlotBaseColor].Texture = tg
		m.Features = m.DerivedFeatures()
		_ = src.Put(assets.EncodeMaterial(mg, &m))
		r := newReg(t, src, nil)
		s, _ := r.NewScope("s")
		h, _ := r.Request(s, mg, assets.KindMaterial)
		pump(t, r, func() bool {
			th, ok := r.Lookup(tg)
			return r.Status(h).State == assets.StateReady && ok && r.Status(th).State == assets.StateReady
		})
		_ = r.ReleaseScope(s)
		if _, ok := r.Lookup(tg); ok {
			t.Error("dependency outlived its scope")
		}
	})
}

// TestHotReloadKeepsHandle: a reload swaps the contents in place under the
// same handle; a broken reload keeps the last good contents.
func TestHotReloadKeepsHandle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src := NewMemSource()
		g := assets.NewGUID()
		_ = src.Put(meshBytes(g, 1))
		r := newReg(t, src, nil)
		var evs []assets.Event
		r.Subscribe(func(e assets.Event) { evs = append(evs, e) })
		s, _ := r.NewScope("s")
		h, _ := r.Request(s, g, assets.KindMesh)
		pump(t, r, func() bool { return r.Status(h).State == assets.StateReady })

		_ = src.Put(meshBytes(g, 2))
		r.Invalidate([]assets.GUID{g})
		pump(t, r, func() bool { return r.Status(h).Revision == 2 })
		if m, _ := r.Mesh(h); m.Position(0)[0] != 2 {
			t.Error("reload did not swap the contents")
		}
		if e := evs[len(evs)-1]; e.Type != assets.EventReloaded || e.Handle != h {
			t.Errorf("event %+v", e)
		}

		bad := meshBytes(g, 3)
		bad[0] ^= 0xff // not a container any more
		src.mu.Lock()
		src.blobs[g] = bad
		src.mu.Unlock()
		r.Invalidate([]assets.GUID{g})
		pump(t, r, func() bool { return r.Status(h).Err != nil })
		st := r.Status(h)
		if st.State != assets.StateReady || st.Revision != 2 || !errors.Is(st.Err, assets.ErrCorrupt) {
			t.Errorf("after a bad reload: %+v", st)
		}
		if m, ok := r.Mesh(h); !ok || m.Position(0)[0] != 2 {
			t.Error("bad reload replaced the last good contents")
		}
		if e := evs[len(evs)-1]; e.Type != assets.EventReloadFailed {
			t.Errorf("event %+v", e)
		}
	})
}

// TestVRAMBudgetDropsMips: with a budget too small for the full chain, a
// texture loads without its top mips, and the drops are counted.
func TestVRAMBudgetDropsMips(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tex := &assets.Texture{Name: "big", Format: assets.TexRGBA8, Width: 256, Height: 256}
		for i := range assets.MaxMips(256, 256) {
			w, h := tex.MipSize(i)
			tex.Mips = append(tex.Mips, make([]byte, assets.TexRGBA8.MipBytes(w, h)))
		}
		g := assets.NewGUID()
		src := NewMemSource()
		_ = src.Put(assets.EncodeTexture(g, tex))
		r := newReg(t, src, func(c *RegistryConfig) { c.MinMipEdge = 32 })
		r.VRAM().SetBudget(200 << 10)
		r.VRAM().Alloc(assets.VRAMRenderTarget, 100<<10) // the renderer's targets
		s, _ := r.NewScope("s")
		h, _ := r.Request(s, g, assets.KindTexture)
		pump(t, r, func() bool { return r.Status(h).State == assets.StateReady })
		got, _ := r.Texture(h)
		if got.Width != 128 || got.GPUBytes() > 100<<10 {
			t.Errorf("loaded %dx%d (%d bytes) under 100 KiB of headroom", got.Width, got.Height, got.GPUBytes())
		}
		st := r.VRAM().Stats()
		if st.MipsDropped != 1 || st.RenderTargets != 100<<10 || st.Used != 100<<10 {
			t.Errorf("stats %+v", st)
		}
		r.VRAM().Alloc(assets.VRAMTexture, got.GPUBytes())
		r.VRAM().Alloc(assets.VRAMTexture, 200<<10)
		if st := r.VRAM().Stats(); st.OverBudget != 1 || st.Peak != st.Used || st.Allocations != 3 {
			t.Errorf("over budget: %+v", st)
		}
		r.VRAM().Free(assets.VRAMTexture, 200<<10)
		if r.VRAM().Headroom() <= 0 {
			t.Error("headroom not restored")
		}
	})
}

func TestDecompressFallback(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := assets.NewGUID()
		tex := &assets.Texture{Name: "bc", Format: assets.TexBC7SRGB, Width: 4, Height: 4, Mips: [][]byte{make([]byte, 16)}}
		tex.Mips[0][0] = 1 << 6 // mode 6, all zero
		src := NewMemSource()
		_ = src.Put(assets.EncodeTexture(g, tex))
		r := newReg(t, src, func(c *RegistryConfig) { c.DecompressTextures = true })
		s, _ := r.NewScope("s")
		h, _ := r.Request(s, g, assets.KindTexture)
		pump(t, r, func() bool { return r.Status(h).State == assets.StateReady })
		got, _ := r.Texture(h)
		if got.Format != assets.TexRGBA8SRGB || len(got.Mips[0]) != 64 {
			t.Errorf("format %s, %d bytes", got.Format, len(got.Mips[0]))
		}
	})
}

// TestDecompressMobileFormats: the fallback decodes ETC2, EAC and ASTC
// as it does BC, to the colour space's RGBA8.
func TestDecompressMobileFormats(t *testing.T) {
	rgba := make([]byte, 4*8*8)
	for i := range rgba {
		rgba[i] = byte(i * 3)
	}
	for _, f := range []assets.TextureFormat{assets.TexETC2RGB8SRGB, assets.TexETC2RGBA8, assets.TexEACRG11, assets.TexASTC4x4SRGB, assets.TexASTC8x8} {
		enc, err := texcodec.Encode(f.GFX(), rgba, 8, 8)
		if err != nil {
			t.Fatal(err)
		}
		got, err := decompressTexture(&assets.Texture{Name: "m", Format: f, Width: 8, Height: 8, Mips: [][]byte{enc}})
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		want, _ := texcodec.Decode(f.GFX(), 8, 8, enc)
		if got.Format != f.Uncompressed() || string(got.Mips[0]) != string(want) {
			t.Errorf("%s decompressed to %s", f, got.Format)
		}
	}
}

// TestGettersDoNotAllocate: the renderer reads assets every frame, and a
// frame without events does not allocate even with subscribers (the
// world plugin subscribes for scene reloads).
func TestGettersDoNotAllocate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src := NewMemSource()
		g := assets.NewGUID()
		_ = src.Put(meshBytes(g, 1))
		r := newReg(t, src, nil)
		defer r.Subscribe(func(assets.Event) {})()
		s, _ := r.NewScope("s")
		h, _ := r.Request(s, g, assets.KindMesh)
		pump(t, r, func() bool { return r.Status(h).State == assets.StateReady })
		if n := testing.AllocsPerRun(100, func() {
			_, _ = r.Mesh(h)
			_, _ = r.Texture(h)
			_ = r.Status(h)
			r.Apply(0)
		}); n != 0 {
			t.Errorf("%v allocations per frame of reads", n)
		}
	})
}

func TestDirSource(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		g := assets.NewGUID()
		if err := os.WriteFile(filepath.Join(dir, g.String()+BakedExt), meshBytes(g, 5), 0o644); err != nil {
			t.Fatal(err)
		}
		ds, err := OpenDirSource(dir, assets.DefaultLimits())
		if err != nil {
			t.Fatal(err)
		}
		defer ds.Close()
		r := newReg(t, ds, nil)
		a, err := r.Load(context.Background(), g)
		if err != nil || a.(*assets.Mesh).Position(0)[0] != 5 {
			t.Fatalf("Load: %v", err)
		}
		if _, err := r.Load(context.Background(), assets.NewGUID()); !errors.Is(err, assets.ErrNotFound) {
			t.Errorf("missing: %v", err)
		}
	})
}

// TestPluginInApp runs the plugin in an App: loads land in PreUpdate.
func TestPluginInApp(t *testing.T) {
	src := NewMemSource()
	g := assets.NewGUID()
	_ = src.Put(meshBytes(g, 9))
	p := NewPlugin(Config{Source: src, VRAMBudget: 1 << 30, Log: slog.New(slog.DiscardHandler)})
	app := core.NewApp(p)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := app.Shutdown(); err != nil {
			t.Error(err)
		}
	}()
	reg := app.MustResource[assets.Registry]()
	if v := app.MustResource[assets.VRAM](); v.Stats().Budget != 1<<30 {
		t.Error("VRAM budget not set")
	}
	s, _ := reg.NewScope("level")
	h, _ := reg.Request(s, g, assets.KindMesh)
	deadline := time.Now().Add(5 * time.Second)
	for reg.Status(h).State != assets.StateReady {
		if time.Now().After(deadline) {
			t.Fatal("not loaded")
		}
		if err := (core.ManualDriver{}).Step(app); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond)
	}
	if got := app.SystemOrder(core.PreUpdate); len(got) != 1 || got[0] != SystemApply {
		t.Errorf("PreUpdate systems %v", got)
	}
}

// TestDirSourceIsExactCase: a baked file named with its GUID in another
// case is not found, on every OS (on Windows and macOS os.Root alone
// would open it), and the error names the file as stored.
func TestDirSourceIsExactCase(t *testing.T) {
	dir := t.TempDir()
	g, h := assets.NewGUID(), assets.NewGUID()
	if err := os.WriteFile(filepath.Join(dir, strings.ToUpper(g.String())+BakedExt), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, h.String()+BakedExt), []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}
	ds, err := OpenDirSource(dir, assets.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	defer ds.Close()
	_, err = ds.Open(t.Context(), g)
	if !errors.Is(err, assets.ErrNotFound) || !strings.Contains(err.Error(), strings.ToUpper(g.String())) {
		t.Errorf("Open(%s) = %v, want not found, naming the upper-case file", g, err)
	}
	if b, err := ds.Open(t.Context(), h); err != nil || string(b) != "y" {
		t.Errorf("Open(%s) = %q, %v", h, b, err)
	}
}

func TestRegistryCloseDuringAdmission(t *testing.T) {
	r, err := NewRegistry(RegistryConfig{Source: newGate(nil), Loaders: 1})
	if err != nil {
		t.Fatal(err)
	}
	// With no loaders, Close must finish both queued and racing loads.
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for i := range 64 {
		wg.Go(func() {
			if _, err := r.Load(ctx, assets.GUID{byte(i + 1)}); !errors.Is(err, assets.ErrClosed) {
				t.Errorf("load %d: %v", i, err)
			}
		})
	}
	r.Close()
	wg.Wait()
	if len(r.q) != 0 || r.flight.inFlight() != 0 {
		t.Fatal("close abandoned a queued request")
	}
}

func TestRegistryLifetime(t *testing.T) {
	src := newGate(nil)
	r, err := NewRegistry(RegistryConfig{Source: src, Loaders: 1})
	if err != nil {
		t.Fatal(err)
	}
	scope, err := r.NewScope("startup")
	if err != nil {
		t.Fatal(err)
	}
	h, err := r.Request(scope, assets.GUID{1}, assets.KindMesh)
	if err != nil {
		t.Fatal(err)
	}
	g := newGroup(t)
	if err := r.Start(g); err != nil {
		t.Fatal(err)
	}
	select {
	case <-src.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("load not started")
	}
	if err := g.Shutdown(2 * time.Second); err != nil {
		t.Fatal(err)
	}
	if src.cancelled.Load() != 1 {
		t.Fatal("pre-start request was not cancelled")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if err := r.Wait(ctx, h); !errors.Is(err, assets.ErrClosed) {
		t.Fatal(err)
	}
	if _, err := r.Load(ctx, assets.GUID{2}); !errors.Is(err, assets.ErrClosed) {
		t.Fatal(err)
	}
}
