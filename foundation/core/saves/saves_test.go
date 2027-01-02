package saves_test

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/saves"
)

// clock advances a minute with every save.
func clock() func() time.Time {
	now := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	return func() time.Time { now = now.Add(time.Minute); return now }
}

func open(t *testing.T, cfg saves.Config) *saves.Store {
	t.Helper()
	if cfg.Now == nil {
		cfg.Now = clock()
	}
	s, err := saves.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}

func save(t *testing.T, s *saves.Store, slot, payload string) saves.Info {
	t.Helper()
	info, err := s.Save(slot, saves.Meta{Name: payload}, []byte(payload))
	if err != nil {
		t.Fatal(err)
	}
	return info
}

func file(s *saves.Store, slot string) string {
	return filepath.Join(s.Dir(), "slot-"+slot+".save")
}

func TestSaveAndList(t *testing.T) {
	dir := t.TempDir()
	s := open(t, saves.Config{Dir: dir, Schema: 3})
	img := image.NewRGBA(image.Rect(10, 10, 1930, 1090))
	for i := range img.Pix {
		img.Pix[i] = 200
	}
	img.Set(10, 10, color.Black)
	first, err := s.Save(saves.Manual(1), saves.Meta{Name: "The café", Played: 90 * time.Minute, Picture: img}, []byte("one"))
	if err != nil {
		t.Fatal(err)
	}
	second := save(t, s, saves.Autosave, "two")
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s = open(t, saves.Config{Dir: dir, Schema: 3})
	list, err := s.List()
	if err != nil || len(list) != 2 || list[0].Slot != "auto" || list[1].Slot != "manual-1" {
		t.Fatalf("list %+v, %v", list, err)
	}
	got := list[1]
	if got.Name != "The café" || got.Played != 90*time.Minute || !got.Saved.Equal(first.Saved) || got.Schema != 3 ||
		got.Revision != first.Revision || got.Revision == second.Revision || got.Err != nil {
		t.Errorf("listed %+v, saved %+v", got, first)
	}
	pic, err := got.Image()
	if err != nil || pic.Bounds().Size() != image.Pt(320, 180) {
		t.Fatal(pic, err)
	}
	if r, _, _, _ := pic.At(200, 100).RGBA(); r>>8 != 200 {
		t.Errorf("the picture has red %d", r>>8)
	}
	if pic, err := list[0].Image(); pic != nil || err != nil {
		t.Error("a save without a picture has", pic, err)
	}
	loaded, err := s.Load("manual-1")
	if err != nil || string(loaded.Payload) != "one" || loaded.Name != got.Name {
		t.Errorf("loaded %+v, %v", loaded, err)
	}
	if err := s.Delete("auto"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load("auto"); !errors.Is(err, saves.ErrMissing) {
		t.Error("a deleted save gives", err)
	}
	if err := s.Delete("auto"); err != nil {
		t.Error("an empty slot:", err)
	}
}

// TestListReadsNoPayload lists a large save with little memory.
func TestListReadsNoPayload(t *testing.T) {
	s := open(t, saves.Config{Dir: t.TempDir()})
	if _, err := s.Save("auto", saves.Meta{}, make([]byte, 64<<20)); err != nil {
		t.Fatal(err)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if list, err := s.List(); err != nil || len(list) != 1 || list[0].Size < 64<<20 {
		t.Fatal(list, err)
	}
	runtime.ReadMemStats(&after)
	if n := after.TotalAlloc - before.TotalAlloc; n > 1<<20 {
		t.Errorf("a listing allocated %d bytes", n)
	}
}

func TestDamage(t *testing.T) {
	for name, damage := range map[string]func([]byte) []byte{
		"empty":       func([]byte) []byte { return nil },
		"cut short":   func(b []byte) []byte { return b[:len(b)-1] },
		"cut early":   func(b []byte) []byte { return b[:12] },
		"longer":      func(b []byte) []byte { return append(b, 0) },
		"zeroed":      func(b []byte) []byte { return make([]byte, len(b)) },
		"header":      func(b []byte) []byte { b[30] ^= 1; return b },
		"header size": func(b []byte) []byte { b[11] = 0xff; return b },
		"payload":     func(b []byte) []byte { b[len(b)-1] ^= 1; return b },
	} {
		t.Run(name, func(t *testing.T) {
			s := open(t, saves.Config{Dir: t.TempDir()})
			save(t, s, "auto", "old")
			good := save(t, s, "auto", "good")
			save(t, s, "auto", "newest")
			b, err := os.ReadFile(file(s, "auto"))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file(s, "auto"), damage(b), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err = s.Load("auto")
			d, ok := errors.AsType[*saves.DamagedError](err)
			if !ok || !errors.Is(err, saves.ErrDamaged) || d.Backup == nil || d.Backup.Revision != good.Revision {
				t.Fatalf("got %v", err)
			}
			if name != "payload" { // only a load finds that one
				list, err := s.List()
				if err != nil || len(list) != 1 || !errors.Is(list[0].Err, saves.ErrDamaged) || list[0].Backup == nil || list[0].Backup.Name != "good" {
					t.Errorf("list %+v, %v", list, err)
				}
			}
			// The damaged file does not push out the good backup.
			for _, next := range []string{"good", "after"} {
				if b, err := s.LoadBackup("auto"); err != nil || string(b.Payload) != "good" {
					t.Errorf("backup %q, %v", b.Payload, err)
				}
				if next == "after" {
					break
				}
				save(t, s, "auto", "after")
			}
			if got, err := s.Load("auto"); err != nil || string(got.Payload) != "after" {
				t.Errorf("loaded %q, %v", got.Payload, err)
			}
		})
	}
}

func TestLostFile(t *testing.T) {
	s := open(t, saves.Config{Dir: t.TempDir()})
	save(t, s, "auto", "one")
	save(t, s, "auto", "two")
	if err := os.Remove(file(s, "auto")); err != nil {
		t.Fatal(err)
	}
	_, err := s.Load("auto")
	if d, ok := errors.AsType[*saves.DamagedError](err); !ok || d.Backup == nil || d.Backup.Name != "one" {
		t.Error(err)
	}
	if list, err := s.List(); err != nil || len(list) != 1 || list[0].Backup == nil {
		t.Error(list, err)
	}
	if err := s.Delete("auto"); err != nil {
		t.Fatal(err)
	}
	if list, err := s.List(); err != nil || len(list) != 0 {
		t.Error(list, err)
	}
}

func TestSchemas(t *testing.T) {
	dir := t.TempDir()
	at := func(schema int, f func(*saves.Store)) {
		t.Helper()
		s := open(t, saves.Config{Dir: dir, Schema: schema})
		f(s)
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
	at(1, func(s *saves.Store) { save(t, s, "auto", "v1") })
	at(2, func(s *saves.Store) {
		if got, err := s.Load("auto"); err != nil || got.Schema != 1 {
			t.Error("an older save gives", got.Schema, err)
		}
		save(t, s, "auto", "v2")
	})
	at(1, func(s *saves.Store) {
		if _, err := s.Load("auto"); !errors.Is(err, saves.ErrNewer) {
			t.Error("a newer save gives", err)
		}
		list, err := s.List()
		if err != nil || len(list) != 1 || list[0].Name != "v2" || !errors.Is(list[0].Err, saves.ErrNewer) {
			t.Errorf("list %+v, %v", list, err)
		}
		if _, err := s.Save("auto", saves.Meta{}, nil); !errors.Is(err, saves.ErrNewer) {
			t.Error("replaced a newer save:", err)
		}
	})
	at(2, func(s *saves.Store) {
		if got, err := s.Load("auto"); err != nil || string(got.Payload) != "v2" {
			t.Errorf("loaded %q, %v", got.Payload, err)
		}
	})
}

// TestNewerLargeSave keeps the save of a newer version that also allows
// larger payloads.
func TestNewerLargeSave(t *testing.T) {
	dir := t.TempDir()
	large := make([]byte, 3<<20)
	newer := open(t, saves.Config{Dir: dir, Schema: 2})
	first, err := newer.Save("auto", saves.Meta{Name: "newer"}, large)
	if err != nil {
		t.Fatal(err)
	}
	if err := newer.Close(); err != nil {
		t.Fatal(err)
	}

	older := open(t, saves.Config{Dir: dir, Schema: 1, MaxPayload: 1 << 10})
	if _, err := older.Load("auto"); !errors.Is(err, saves.ErrNewer) || errors.Is(err, saves.ErrDamaged) {
		t.Error("loading gives", err)
	}
	if _, _, err := older.Export("auto"); !errors.Is(err, saves.ErrNewer) {
		t.Error("exporting gives", err)
	}
	if _, err := older.Save("auto", saves.Meta{Name: "older"}, []byte("v1")); !errors.Is(err, saves.ErrNewer) {
		t.Error("replaced a newer save:", err)
	}
	if err := older.Close(); err != nil {
		t.Fatal(err)
	}

	newer = open(t, saves.Config{Dir: dir, Schema: 2})
	if got, err := newer.Load("auto"); err != nil || got.Revision != first.Revision || !bytes.Equal(got.Payload, large) {
		t.Errorf("the newer save is now %q, %v", got.Name, err)
	}
	if err := newer.Close(); err != nil {
		t.Fatal(err)
	}

	// Without a newer version, a save over the limit is still damaged.
	same := open(t, saves.Config{Dir: dir, Schema: 2, MaxPayload: 1 << 10})
	if _, err := same.Load("auto"); !errors.Is(err, saves.ErrDamaged) {
		t.Error("a save over the limit gives", err)
	}
}

func TestImport(t *testing.T) {
	a, b := open(t, saves.Config{Dir: t.TempDir()}), open(t, saves.Config{Dir: t.TempDir()})
	first := save(t, a, "auto", "one")
	one, _, err := a.Export("auto")
	if err != nil {
		t.Fatal(err)
	}
	save(t, a, "auto", "two")
	two, _, err := a.Export("auto")
	if err != nil {
		t.Fatal(err)
	}
	if rev, err := saves.Revision(one); err != nil || rev != first.Revision {
		t.Error("the bytes have revision", rev, err)
	}
	if _, err := saves.Revision(one[:len(one)-1]); !errors.Is(err, saves.ErrDamaged) {
		t.Error("damaged bytes have a revision:", err)
	}
	if info, err := b.Import("manual-1", one, ""); err != nil || info.Revision != first.Revision {
		t.Fatal(info, err)
	}
	for _, replaces := range []string{"", "other"} {
		if _, err := b.Import("manual-1", two, replaces); !errors.Is(err, saves.ErrChanged) {
			t.Errorf("replacing %q: %v", replaces, err)
		}
	}
	if _, err := b.Import("manual-1", two[:len(two)-1], saves.Any); !errors.Is(err, saves.ErrDamaged) {
		t.Error("imported a damaged save:", err)
	}
	if _, err := b.Import("manual-1", two, first.Revision); err != nil {
		t.Fatal(err)
	}
	// Importing the same again must not push out the backup.
	if _, err := b.Import("manual-1", two, saves.Any); err != nil {
		t.Fatal(err)
	}
	if got, err := b.LoadBackup("manual-1"); err != nil || string(got.Payload) != "one" {
		t.Errorf("backup %q, %v", got.Payload, err)
	}
}

func TestRefuses(t *testing.T) {
	dir := t.TempDir()
	left := filepath.Join(dir, ".slot-auto.save.tmp.123")
	if err := os.WriteFile(left, []byte("half"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := open(t, saves.Config{Dir: dir, MaxPayload: 10})
	if _, err := os.Stat(left); !errors.Is(err, os.ErrNotExist) {
		t.Error("the file left by a crash is still there")
	}
	for _, slot := range []string{"", "-a", "../a", "A", "a.b", "a/b", strings.Repeat("a", 49)} {
		if _, err := s.Save(slot, saves.Meta{}, nil); err == nil {
			t.Errorf("accepted slot %q", slot)
		}
	}
	if _, err := s.Save("auto", saves.Meta{}, make([]byte, 11)); err == nil {
		t.Error("accepted a payload over the limit")
	}
	if _, err := s.Save("auto", saves.Meta{Name: "\xff"}, nil); err == nil {
		t.Error("accepted a name that is not text")
	}
	if _, err := saves.Open(saves.Config{Dir: dir}); !errors.Is(err, core.ErrInstanceLocked) {
		t.Error("opened the folder twice:", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save("auto", saves.Meta{}, nil); !errors.Is(err, saves.ErrClosed) {
		t.Error("saved after Close:", err)
	}
}

func TestPlayerFolder(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("core tests the table of folders for every system")
	}
	home := t.TempDir()
	for _, v := range []string{"XDG_DATA_HOME", "XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME", "XDG_RUNTIME_DIR"} {
		t.Setenv(v, "")
	}
	t.Setenv("HOME", home)
	s := open(t, saves.Config{App: "my.game"})
	if want := filepath.Join(home, ".local/share/my.game/saves"); s.Dir() != want {
		t.Errorf("the saves are in %s, not %s", s.Dir(), want)
	}
	if _, err := saves.Open(saves.Config{}); err == nil {
		t.Error("opened without a game ID or folder")
	}
}

func TestPlugin(t *testing.T) {
	p := saves.NewPlugin(saves.Config{Dir: t.TempDir()})
	app := core.NewApp(p)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	frame := func() {
		t.Helper()
		if err := (core.ManualDriver{}).Step(app); err != nil {
			t.Fatal(err)
		}
	}
	// Frames go on while the disk is stuck.
	stuck, running := make(chan struct{}), make(chan struct{})
	var order []string
	do := func(name string, work func(*saves.Store) error) {
		t.Helper()
		if err := p.Do(work, func(err error) { order = append(order, fmt.Sprint(name, " ", err != nil)) }); err != nil {
			t.Fatal(err)
		}
	}
	do("slow", func(*saves.Store) error { close(running); <-stuck; return nil })
	do("panic", func(*saves.Store) error { panic("x") })
	do("load", func(s *saves.Store) error { _, err := s.Load("auto"); return err })
	<-running
	for range 10 {
		frame()
	}
	if len(order) != 0 {
		t.Fatal("done too early", order)
	}
	close(stuck)
	for end := time.Now().Add(10 * time.Second); len(order) < 3 && time.Now().Before(end); time.Sleep(time.Millisecond) {
		frame()
	}
	if !slices.Equal(order, []string{"slow false", "panic true", "load true"}) {
		t.Error(order)
	}
	// A save asked for in the last frame is still written.
	if err := p.Do(func(s *saves.Store) error {
		time.Sleep(50 * time.Millisecond)
		_, err := s.Save("auto", saves.Meta{}, []byte("last"))
		return err
	}, nil); err != nil {
		t.Fatal(err)
	}
	if err := app.Shutdown(); err != nil {
		t.Fatal(err)
	}
	s := open(t, saves.Config{Dir: p.Store().Dir()})
	if got, err := s.Load("auto"); err != nil || !bytes.Equal(got.Payload, []byte("last")) {
		t.Error(got, err)
	}
}

// TestDoneWaitsForRoom: a full queue of the app delays the results, in their
// order, but not the work, and loses none.
func TestDoneWaitsForRoom(t *testing.T) {
	p := saves.NewPlugin(saves.Config{Dir: t.TempDir()})
	app := core.NewApp(p)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	fill := func() {
		t.Helper()
		for app.Post(func() {}) == nil {
		}
	}
	fill()
	worked := make(chan int, 3)
	var done []int
	for i := range 3 {
		if err := p.Do(func(*saves.Store) error { worked <- i; return nil }, func(error) { done = append(done, i) }); err != nil {
			t.Fatal(err)
		}
	}
	for range 3 {
		select {
		case <-worked:
		case <-time.After(10 * time.Second):
			t.Fatal("the work waits for a frame")
		}
	}
	time.Sleep(20 * time.Millisecond) // the last result is refused too
	for end := time.Now().Add(10 * time.Second); len(done) < 3 && time.Now().Before(end); time.Sleep(time.Millisecond) {
		if err := (core.ManualDriver{}).Step(app); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(done, []int{0, 1, 2}) {
		t.Errorf("results of %v, want of all three in order", done)
	}

	// A result that cannot be delivered does not hold up the end.
	fill()
	if err := p.Do(func(*saves.Store) error { return nil }, func(error) {}); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := app.Shutdown(); err != nil || time.Since(start) > core.DefaultShutdownTimeout/2 {
		t.Errorf("shut down after %v: %v", time.Since(start), err)
	}
}
