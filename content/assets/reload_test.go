package assets

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// A slow texture must never let the material become visible on its own.
type slowTexture struct {
	*MemSource
	texture assets.GUID
	delay   chan struct{}
}

func (s *slowTexture) Open(ctx context.Context, g assets.GUID) ([]byte, error) {
	if g == s.texture && s.delay != nil {
		select {
		case <-s.delay:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return s.MemSource.Open(ctx, g)
}
func (s *slowTexture) putPair(t *testing.T, material, texture assets.GUID, name string) {
	t.Helper()
	tex := newPlaceholders().texture
	tex.Name = name
	if err := s.Put(assets.EncodeTexture(texture, &tex)); err != nil {
		t.Fatal(err)
	}
	m := assets.DefaultMaterial()
	m.Name = name
	m.Textures[assets.SlotBaseColor].Texture = texture
	m.Features = m.DerivedFeatures()
	if err := s.Put(assets.EncodeMaterial(material, &m)); err != nil {
		t.Fatal(err)
	}
}
func TestAtomicHotReload(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		mg, tg, other := assets.NewGUID(), assets.NewGUID(), assets.NewGUID()
		src := &slowTexture{MemSource: NewMemSource(), texture: tg}
		src.putPair(t, mg, tg, "first")
		if err := src.Put(meshBytes(other, 1)); err != nil {
			t.Fatal(err)
		}
		r := newReg(t, src, nil)
		scope, _ := r.NewScope("level")
		h, _ := r.Request(scope, mg, assets.KindMaterial)
		mh, _ := r.Request(scope, other, assets.KindMesh)
		pump(t, r, func() bool { return r.Pending() == 0 })
		th, ok := r.Lookup(tg)
		if !ok {
			t.Fatal("missing texture")
		}
		oldMat, _ := r.Material(h)
		oldTex, _ := r.Texture(th)
		pair := func(want string) {
			t.Helper()
			m, mok := r.Material(h)
			tx, tok := r.Texture(th)
			if !mok || !tok || m.Name != tx.Name || want != "" && m.Name != want {
				t.Fatalf("mixed frame %q + %q, want %q", m.Name, tx.Name, want)
			}
		}
		r.Subscribe(func(e assets.Event) { pair("") })
		pair("first")
		src.delay = make(chan struct{})
		src.putPair(t, mg, tg, "second")
		if err := src.Put(meshBytes(other, 2)); err != nil {
			t.Fatal(err)
		}
		r.Invalidate([]assets.GUID{mg, tg, other, mg})
		synctest.Wait()
		for range 4 {
			r.Apply(time.Nanosecond)
			pair("first")
		}
		if r.Status(mh).Revision != 2 {
			t.Fatal("unrelated mesh waited for the texture")
		}
		close(src.delay)
		synctest.Wait()
		r.Apply(time.Nanosecond)
		pair("second")
		if oldMat.Name != "first" || oldTex.Name != "first" {
			t.Fatal("old frame mutated")
		}
		src.putPair(t, mg, tg, "third")
		src.mu.Lock()
		valid := src.blobs[tg]
		src.blobs[tg] = []byte("corrupt")
		src.mu.Unlock()
		r.Invalidate([]assets.GUID{mg, tg})
		synctest.Wait()
		r.Apply(0)
		pair("second")
		for _, handle := range []assets.Handle{h, th} {
			st := r.Status(handle)
			if !errors.Is(st.Err, assets.ErrCorrupt) || st.Revision != 2 {
				t.Fatal(st)
			}
		}
		if err := src.Put(valid); err != nil {
			t.Fatal(err)
		}
		r.Invalidate([]assets.GUID{tg})
		pump(t, r, func() bool { return r.Status(h).Revision == 3 })
		pair("third")
		if r.Status(th).Revision != 3 || r.Status(h).Err != nil || r.Status(th).Err != nil {
			t.Fatal("pair not recovered")
		}
	})
}

func TestReloadReplacesDependency(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		mg, original, next := assets.NewGUID(), assets.NewGUID(), assets.NewGUID()
		src := &slowTexture{MemSource: NewMemSource(), texture: next}
		src.putPair(t, mg, original, "old")
		r := newReg(t, src, nil)
		first, _ := r.NewScope("scene")
		second, _ := r.NewScope("preview")
		h, _ := r.Request(first, mg, assets.KindMaterial)
		pump(t, r, func() bool { return r.Pending() == 0 })
		th, _ := r.Request(first, original, assets.KindTexture)
		// Request an already loaded parent into a second scope.
		if h2, _ := r.Request(second, mg, assets.KindMaterial); h2 != h {
			t.Fatal("different handle")
		}
		src.putPair(t, mg, next, "replacement")
		src.mu.Lock()
		valid := src.blobs[next]
		delete(src.blobs, next)
		src.mu.Unlock()
		r.Invalidate([]assets.GUID{mg})
		pump(t, r, func() bool { return r.Status(h).Err != nil })
		if a, _ := r.Material(h); a.Name != "old" {
			t.Fatal(a.Name)
		}
		if _, ok := r.Lookup(next); ok {
			t.Fatal("retained failed provisional texture")
		}
		if err := src.Put(valid); err != nil {
			t.Fatal(err)
		}
		src.delay = make(chan struct{})
		r.Invalidate([]assets.GUID{next})
		synctest.Wait()
		r.Apply(0)
		synctest.Wait()
		r.Apply(0)
		if r.Status(h).Revision != 1 || r.Pending() != 1 {
			t.Fatal("new material visible before its texture", r.Status(h), r.Pending())
		}
		close(src.delay)
		pump(t, r, func() bool { return r.Status(h).Revision == 2 })
		nextHandle, ok := r.Lookup(next)
		if tex, ready := r.Texture(nextHandle); !ok || !ready || tex.Name != "replacement" {
			t.Fatal(tex.Name, ok, ready)
		}
		if r.Status(th).State != assets.StateReady {
			t.Fatal("released explicit hold")
		}
		if err := r.Release(first, th); err != nil {
			t.Fatal(err)
		}
		if _, ok := r.Lookup(original); ok {
			t.Fatal("old dependency outlived last use")
		}
		if err := r.ReleaseScope(first); err != nil {
			t.Fatal(err)
		}
		if r.Status(nextHandle).State != assets.StateReady {
			t.Fatal("second scope lost its dependency")
		}
		if err := r.Release(second, h); err != nil {
			t.Fatal(err)
		}
		if _, ok := r.Lookup(next); ok {
			t.Fatal("new dependency outlived material")
		}
	})
}

func TestReloadSupersededAndReleased(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		mg, tg := assets.NewGUID(), assets.NewGUID()
		src := &slowTexture{MemSource: NewMemSource(), texture: tg}
		src.putPair(t, mg, tg, "old")
		r := newReg(t, src, nil)
		s, _ := r.NewScope("s")
		h, _ := r.Request(s, mg, assets.KindMaterial)
		pump(t, r, func() bool { return r.Pending() == 0 })
		src.delay = make(chan struct{})
		for _, version := range []string{"discarded", "latest"} {
			src.putPair(t, mg, tg, version)
			r.Invalidate([]assets.GUID{mg, tg})
			synctest.Wait()
			r.Apply(0)
			if r.Status(h).Revision != 1 {
				t.Fatal("published early")
			}
		}
		close(src.delay)
		pump(t, r, func() bool { return r.Status(h).Revision == 2 })
		if m, _ := r.Material(h); m.Name != "latest" {
			t.Fatal(m.Name)
		}
		src.delay = make(chan struct{})
		r.Invalidate([]assets.GUID{mg, tg})
		synctest.Wait()
		r.Apply(0)
		if err := r.ReleaseScope(s); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		r.Apply(0)
		if len(r.staged) != 0 || len(r.byGUID) != 0 || r.flight.inFlight() != 0 || r.Pending() != 0 {
			t.Fatal("reload survived last release")
		}
	})
}

// putMaterial stores a material that uses textures, in its first slots.
func putMaterial(t *testing.T, src *MemSource, g assets.GUID, name string, textures ...assets.GUID) {
	t.Helper()
	m := assets.DefaultMaterial()
	m.Name = name
	for i, tex := range textures {
		m.Textures[[]assets.TextureSlot{assets.SlotBaseColor, assets.SlotNormal}[i]].Texture = tex
	}
	m.Features = m.DerivedFeatures()
	if err := src.Put(assets.EncodeMaterial(g, &m)); err != nil {
		t.Fatal(err)
	}
}

func putTexture(t *testing.T, src *MemSource, g assets.GUID) {
	t.Helper()
	tex := newPlaceholders().texture
	if err := src.Put(assets.EncodeTexture(g, &tex)); err != nil {
		t.Fatal(err)
	}
}

// settle applies everything that can finish without a further change.
func settle(r *Registry) {
	for range 4 {
		synctest.Wait()
		r.Apply(0)
	}
}

// A texture outside the rejected group that is repaired retries the material
// which it refused.
func TestReloadRetriesAfterBlocker(t *testing.T) {
	for name, breakIt := range map[string]func(*testing.T, *MemSource, assets.GUID){
		"missing": func(*testing.T, *MemSource, assets.GUID) {},
		"wrong kind": func(t *testing.T, src *MemSource, g assets.GUID) {
			if err := src.Put(meshBytes(g, 1)); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				edited, bad, good := assets.NewGUID(), assets.NewGUID(), assets.NewGUID()
				src := NewMemSource()
				putTexture(t, src, good)
				breakIt(t, src, bad)
				putMaterial(t, src, edited, "old", good)
				r := newReg(t, src, nil)
				s, _ := r.NewScope("level")
				if _, err := r.Request(s, bad, assets.KindInvalid); err != nil {
					t.Fatal(err)
				}
				h, _ := r.Request(s, edited, assets.KindMaterial)
				pump(t, r, func() bool { return r.Pending() == 0 })
				putMaterial(t, src, edited, "new", bad)
				r.Invalidate([]assets.GUID{edited})
				pump(t, r, func() bool { return r.Status(h).Err != nil })
				putTexture(t, src, bad)
				r.Invalidate([]assets.GUID{bad})
				settle(r)
				if m, _ := r.Material(h); m.Name != "new" || r.Status(h).Err != nil {
					t.Fatalf("material %q, %v", m.Name, r.Status(h).Err)
				}
			})
		})
	}
}

// A texture in its first load takes no part in the failure of a material that
// was edited to use it and a broken one.
func TestReloadFailureSparesFirstLoad(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		edited, old, good, bad := assets.NewGUID(), assets.NewGUID(), assets.NewGUID(), assets.NewGUID()
		src := &slowTexture{MemSource: NewMemSource(), texture: good, delay: make(chan struct{})}
		putTexture(t, src.MemSource, old)
		putTexture(t, src.MemSource, good)
		putMaterial(t, src.MemSource, edited, "old", old)
		r := newReg(t, src, nil)
		s, _ := r.NewScope("level")
		h, _ := r.Request(s, edited, assets.KindMaterial)
		pump(t, r, func() bool { return r.Pending() == 0 })
		th, _ := r.Request(s, good, assets.KindTexture)
		putMaterial(t, src.MemSource, edited, "new", good, bad)
		r.Invalidate([]assets.GUID{edited})
		settle(r)
		close(src.delay)
		settle(r)
		if st := r.Status(th); st.State != assets.StateReady || st.Err != nil {
			t.Errorf("good texture: %v, %v", st.State, st.Err)
		}
		if m, _ := r.Material(h); m.Name != "old" || !errors.Is(r.Status(h).Err, assets.ErrNotFound) {
			t.Errorf("material %q, %v", m.Name, r.Status(h).Err)
		}
		putTexture(t, src.MemSource, bad)
		r.Invalidate([]assets.GUID{bad})
		settle(r)
		if m, _ := r.Material(h); m.Name != "new" || r.Status(h).Err != nil {
			t.Errorf("after the repair: material %q, %v", m.Name, r.Status(h).Err)
		}
	})
}
