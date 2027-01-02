package filehistory

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

type folder struct {
	t   *testing.T
	dir string
	*Log
	cfg Config
}

// history opens the history of a new folder with the files given.
func history(t *testing.T, cfg Config, files map[string]string) *folder {
	t.Helper()
	f := &folder{t: t, dir: t.TempDir(), cfg: cfg}
	for name, data := range files {
		f.write(name, data)
	}
	f.open()
	return f
}

func kept(t *testing.T) Config { return Config{Dir: filepath.Join(t.TempDir(), "history")} }

func (f *folder) open() {
	f.t.Helper()
	l, err := Open(f.dir, f.cfg)
	if err != nil {
		f.t.Fatal(err)
	}
	if err := l.Scan(f.t.Context()); err != nil {
		f.t.Fatal(err)
	}
	f.Log = l
	f.t.Cleanup(func() { _ = l.Close() })
}

func (f *folder) reopen() {
	f.t.Helper()
	if err := f.Close(); err != nil {
		f.t.Fatal(err)
	}
	f.open()
}

func (f *folder) write(name, data string) {
	f.t.Helper()
	p := filepath.Join(f.dir, name)
	if err := errors.Join(os.MkdirAll(filepath.Dir(p), 0o755), os.WriteFile(p, []byte(data), 0o644)); err != nil {
		f.t.Fatal(err)
	}
}

// save writes a file and lets the history see it.
func (f *folder) save(name, data string) uint64 {
	f.t.Helper()
	f.write(name, data)
	return f.see(name)
}

func (f *folder) remove(name string) uint64 {
	f.t.Helper()
	if err := os.RemoveAll(filepath.Join(f.dir, name)); err != nil {
		f.t.Fatal(err)
	}
	return f.see(name)
}

func (f *folder) see(names ...string) uint64 {
	f.t.Helper()
	if err := f.Update(names); err != nil {
		f.t.Fatal(err)
	}
	n, _, _, _ := f.Newest()
	return n
}

// files returns what is on disk.
func (f *folder) files() map[string]string {
	f.t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(f.dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		rel, _ := filepath.Rel(f.dir, p)
		out[filepath.ToSlash(rel)] = string(b)
		return err
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return out
}

func (f *folder) want(files map[string]string) {
	f.t.Helper()
	if got := f.files(); !maps.Equal(got, files) {
		f.t.Fatalf("files %q, want %q", got, files)
	}
}

func (f *folder) restore(seq uint64, dir string) []Record {
	f.t.Helper()
	rows, err := f.Restore(seq, dir, 1000, false)
	if err != nil {
		f.t.Fatal(err)
	}
	return rows
}

func describe(rows []Record) string {
	var out []string
	for _, r := range rows {
		out = append(out, r.Change+" "+r.Path)
	}
	return strings.Join(out, ", ")
}

func TestRestore(t *testing.T) {
	start := map[string]string{"a.txt": "a1", "scenes/hall.scene": "hall", "scenes/room.scene": "room1"}
	f := history(t, kept(t), start)
	f.save("a.txt", "a2!")
	f.save("scenes/room.scene", "room2!")
	f.remove("scenes/hall.scene")
	middle := f.save("scenes/new.scene", "new")
	was := f.files()
	f.save("scenes/room.scene", "room three")

	plan, err := f.Restore(0, "", 1000, true)
	if err != nil || describe(plan) != "edited a.txt, added scenes/hall.scene, deleted scenes/new.scene, edited scenes/room.scene" {
		t.Fatalf("plan %q, %v", describe(plan), err)
	}
	if n, _, _, _ := f.Newest(); n != middle+1 || f.files()["a.txt"] != "a2!" {
		t.Fatal("a dry run changed something")
	}
	f.restore(middle, "")
	f.want(was)
	first := f.restore(0, "")
	f.want(start)
	f.restore(first[0].Seq-1, "") // undo
	f.want(was)
	f.restore(0, "scenes/room.scene")
	was["scenes/room.scene"] = "room1"
	f.want(was)
	if rows := f.restore(0, "scenes/room.scene"); len(rows) != 0 {
		t.Errorf("again: %q", describe(rows))
	}
	data, size, err := f.Read(middle, "scenes/room.scene", 3)
	if err != nil || string(data) != "roo" || size != 6 {
		t.Errorf("read %q of %d, %v", data, size, err)
	}
}

// A save that the watcher has not told of yet is kept before it is replaced.
func TestRestoreKeepsUnseenSave(t *testing.T) {
	f := history(t, kept(t), map[string]string{"a.txt": "one"})
	f.save("a.txt", "two!")
	f.write("a.txt", "unseen work")
	rows := f.restore(0, "a.txt")
	f.want(map[string]string{"a.txt": "one"})
	f.restore(rows[0].Seq-1, "a.txt")
	f.want(map[string]string{"a.txt": "unseen work"})
}

// The history goes on after a restart, with what changed in between.
func TestRestart(t *testing.T) {
	f := history(t, kept(t), map[string]string{"a.txt": "a1", "b.txt": "b", "same.txt": "same"})
	id := f.ID()
	f.save("a.txt", "a2!")
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Restore(0, "", 1000, false); !errors.Is(err, fs.ErrClosed) {
		t.Errorf("after Close: %v", err)
	}
	f.write("a.txt", "a three")
	f.write("c.txt", "c")
	if err := os.Remove(filepath.Join(f.dir, "b.txt")); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(f.dir, "same.txt"), later, later); err != nil {
		t.Fatal(err)
	}
	f.open()
	rows, _, _, err := f.Before(100, "", 100)
	if got := describe(rows); err != nil || got != "added c.txt, deleted b.txt, edited a.txt, edited a.txt" {
		t.Fatalf("%q, %v", got, err)
	}
	if newest, start, _, _ := f.Newest(); f.ID() != id || newest != 4 || start != 4 {
		t.Errorf("id %s %s, newest %d, start %d", f.ID(), id, newest, start)
	}
	f.reopen()
	if n, _, _, _ := f.Newest(); n != 4 {
		t.Errorf("a quiet restart recorded something: %d", n)
	}
	f.restore(1, "")
	f.want(map[string]string{"a.txt": "a2!", "b.txt": "b", "same.txt": "same"})
	f.reopen()
	f.restore(0, "")
	f.want(map[string]string{"a.txt": "a1", "b.txt": "b", "same.txt": "same"})
}

// A crash may cut the last line, or the first scan.
func TestCrash(t *testing.T) {
	f := history(t, kept(t), map[string]string{"a.txt": "a1"})
	f.save("a.txt", "a2!")
	f.save("a.txt", "a three")
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(f.cfg.Dir, journalName)
	journal, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, journal[:len(journal)-9], 0o600); err != nil {
		t.Fatal(err)
	}
	f.open()
	if n, _, _, _ := f.Newest(); n != 2 { // seen again by the scan
		t.Errorf("newest %d", n)
	}
	f.restore(1, "")
	f.want(map[string]string{"a.txt": "a2!"})
	id := f.ID()
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	header, _, _ := strings.Cut(string(journal), "\n")
	if err := os.WriteFile(name, []byte(header+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.open()
	if n, _, _, _ := f.Newest(); n != 0 || f.ID() == id {
		t.Errorf("an unfinished store goes on: %d", n)
	}
	if len(f.store.objects) != 1 {
		t.Errorf("%d contents left", len(f.store.objects))
	}

	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(f.dir, f.cfg); err == nil {
		t.Error("opened a store with a damaged header")
	}
}

func TestSameContentsCompaction(t *testing.T) {
	cfg := kept(t)
	cfg.MaxRecords = 4
	f := history(t, cfg, map[string]string{"a": "one"})
	seq := f.save("a", "two!")
	f.reopen()
	since := f.since
	for i := range 13 {
		if i > 0 && i%2 == 0 {
			f.reopen()
		}
		_, _, changed, _ := f.Newest()
		stamp := time.Unix(1_700_000_000+int64(i)*10, 0)
		if err := os.Chtimes(filepath.Join(f.dir, "a"), stamp, stamp); err != nil {
			t.Fatal(err)
		}
		if f.see("a") != seq {
			t.Fatal("same contents recorded as an edit")
		}
		select {
		case <-changed:
			t.Fatal("same contents woke a watcher")
		default:
		}
	}
	f.reopen()
	journal, err := os.ReadFile(filepath.Join(cfg.Dir, journalName))
	if err != nil {
		t.Fatal(err)
	}
	// Header, base file, edit, ready marker and one save since compaction.
	if lines := strings.Count(string(journal), "\n"); lines != 5 {
		t.Errorf("journal has %d lines after 13 identical saves, want 5", lines)
	}
	if !f.since.Equal(since) || f.oldest() != 0 {
		t.Fatal("compacting identical saves moved the start of history")
	}
	f.restore(0, "")
	f.want(map[string]string{"a": "one"})
}

func TestSharedContentsAtByteLimit(t *testing.T) {
	cfg := kept(t)
	cfg.MaxBytes = 8
	f := history(t, cfg, map[string]string{"a": "aaaa", "b": "aaaa", "c": "cccc"})
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	stamp := time.Unix(1_700_000_000, 0)
	if err := os.Chtimes(filepath.Join(f.dir, "a"), stamp, stamp); err != nil {
		t.Fatal(err)
	}
	f.open()
	if n, _, _, _ := f.Newest(); n != 0 {
		t.Fatalf("newest change after touching a shared file: %d, want 0", n)
	}
	if data, _, err := f.Read(0, "a", 4); err != nil || string(data) != "aaaa" {
		t.Fatalf("shared contents after restart: %q, %v", data, err)
	}
	// An extra copy fits. Different contents of the same size do not.
	seq := f.save("d", "aaaa")
	if data, _, err := f.Read(seq, "d", 4); err != nil || string(data) != "aaaa" {
		t.Fatalf("new copy: %q, %v", data, err)
	}
	seq = f.save("e", "eeee")
	if _, _, err := f.Read(seq, "e", 4); !errors.Is(err, ErrNotFound) {
		t.Fatalf("kept distinct contents beyond the limit: %v", err)
	}
	// Replacing the only copy of c frees four bytes. Replacing a leaves b and d.
	seq = f.save("c", "ccc")
	if data, _, err := f.Read(seq, "c", 4); err != nil || string(data) != "ccc" {
		t.Fatalf("replacement: %q, %v", data, err)
	}
	seq = f.save("a", "aa")
	if _, _, err := f.Read(seq, "a", 4); !errors.Is(err, ErrNotFound) {
		t.Fatalf("kept contents beyond the limit: %v", err)
	}
	if f.store.bytes != 7 {
		t.Fatalf("stored %d bytes, want 7", f.store.bytes)
	}
}

func TestLimits(t *testing.T) {
	cfg := kept(t)
	cfg.MaxRecords, cfg.MaxFile, cfg.MaxBytes = 20, 100, 1000
	f := history(t, cfg, map[string]string{"a.txt": "a", "big.bin": strings.Repeat("b", 101), "still.txt": "still"})
	for i := range 95 {
		f.save("a.txt", fmt.Sprintf("version %d", i))
	}
	if len(f.records) > 20 || len(f.records) < 15 {
		t.Errorf("%d records", len(f.records))
	}
	oldest := f.oldest()
	if _, err := f.Restore(oldest-1, "", 1000, true); !errors.Is(err, ErrNotFound) {
		t.Errorf("a dropped version: %v", err)
	}
	if _, _, _, missed, _ := f.After(0, "", 10); !missed {
		t.Error("nothing missed")
	}
	f.reopen()
	f.restore(oldest, "")
	if got := f.files()["a.txt"]; got != fmt.Sprintf("version %d", oldest-1) {
		t.Errorf("restored %q", got)
	}

	// By size, too: ten versions of 100 bytes fill the store.
	for i := range 30 {
		f.save("a.txt", fmt.Sprintf("%0100d", i))
		if f.store.bytes > 1000 {
			t.Fatalf("%d bytes", f.store.bytes)
		}
	}
	if len(f.records) < 5 {
		t.Errorf("only %d records left", len(f.records))
	}
	f.restore(f.oldest(), "")

	// A large file is recorded without contents, and nothing is lost for it.
	f.save("big.bin", "small now")
	if _, err := f.Restore(f.newest-1, "", 1000, false); !errors.Is(err, ErrNotFound) {
		t.Errorf("contents never kept: %v", err)
	}
	seq := f.save("big.bin", strings.Repeat("c", 200))
	if _, err := f.Restore(seq-1, "big.bin", 1000, false); !errors.Is(err, ErrConflict) {
		t.Errorf("would lose the current contents: %v", err)
	}
	if got := f.files()["big.bin"]; got != strings.Repeat("c", 200) {
		t.Errorf("changed to %q", got)
	}
}

// TestByteLimitKeepsHistory: a full store makes room by dropping its oldest
// versions, not all of them, also when the files themselves fill most of it.
func TestByteLimitKeepsHistory(t *testing.T) {
	for _, still := range []int{1, 90_000} {
		cfg := kept(t)
		cfg.MaxBytes = 100_000 // far fewer versions fit than MaxRecords
		f := history(t, cfg, map[string]string{"still.bin": strings.Repeat("s", still), "big.bin": "0"})
		room := (100_000 - still) / 1000
		for i := range 3 * room {
			f.save("big.bin", fmt.Sprintf("%01000d", i))
			if f.store.bytes > cfg.MaxBytes {
				t.Fatalf("%d bytes", f.store.bytes)
			}
			if n := len(f.records); i >= room && n < room*8/10 {
				t.Fatalf("save %d left %d versions where %d fit", i, n, room)
			}
		}
		f.restore(f.oldest(), "")
	}
}

// TestKeepsLater: contents that did not fit are kept once there is room.
func TestKeepsLater(t *testing.T) {
	a, b := strings.Repeat("a", 700), strings.Repeat("b", 600)
	start := func(t *testing.T) *folder {
		cfg := kept(t)
		cfg.MaxBytes = 1000
		f := history(t, cfg, map[string]string{"a": a, "b": b})
		if f.known["a"].hash == "" || f.known["b"].hash != "" {
			t.Fatal("want a kept and b not")
		}
		return f
	}
	undo := func(t *testing.T, f *folder, seq uint64) {
		t.Helper()
		if f.newest != seq {
			t.Errorf("keeping b is no change: %s", describe(f.records))
		}
		if rows, err := f.Versions("b"); err != nil || len(rows) != 1 || !rows[0].Kept || rows[0].Size != 600 {
			t.Errorf("versions of b: %+v, %v", rows, err)
		}
		f.save("b", "edited")
		f.reopen()
		f.restore(seq, "b")
		if f.files()["b"] != b {
			t.Error("b is not back")
		}
	}
	t.Run("room", func(t *testing.T) {
		f := start(t)
		undo(t, f, f.remove("a"))
	})
	t.Run("restart", func(t *testing.T) {
		f := start(t)
		if err := errors.Join(f.Close(), os.Remove(filepath.Join(f.dir, "a"))); err != nil {
			t.Fatal(err)
		}
		f.open()
		undo(t, f, 1)
	})
	t.Run("disk", func(t *testing.T) {
		// The store's folder does not take b at first, as on a full disk.
		f := start(t)
		f.save("b", "a short b")
		objects := filepath.Join(f.store.dir, "objects")
		if err := errors.Join(os.Rename(objects, objects+".away"), os.WriteFile(objects, nil, 0o600)); err != nil {
			t.Fatal(err)
		}
		seq := f.save("b", "other")
		if f.known["b"].hash != "" {
			t.Fatal("b is kept")
		}
		if err := errors.Join(os.Remove(objects), os.Rename(objects+".away", objects)); err != nil {
			t.Fatal(err)
		}
		// b is as it was then, though its contents are kept only now.
		if rows := f.restore(seq, ""); len(rows) != 0 {
			t.Errorf("restored %s", describe(rows))
		}
		if r := f.records[len(f.records)-1]; f.newest != seq || !r.Kept {
			t.Errorf("newest %+v", r)
		}
		f.save("b", "edited")
		f.restore(seq, "b")
		if f.files()["b"] != "other" {
			t.Error("b is not back")
		}
	})
}

func TestRestoreRefuses(t *testing.T) {
	f := history(t, kept(t), map[string]string{"a": "file", "b": "b", "c/d": "d"})
	f.save("b", "b2!")
	f.remove("a")
	f.save("a/deep", "x")
	// a is a folder now, which must not lose what it holds beside a file.
	f.write("a/.hidden", "h")
	if _, err := f.Restore(0, "a", 1000, false); !errors.Is(err, ErrConflict) {
		t.Errorf("over a folder: %v", err)
	}
	if _, err := f.Restore(0, "", 1, true); !errors.Is(err, ErrConflict) {
		t.Errorf("over the limit: %v", err)
	}
	if _, _, err := f.Read(0, "none", 10); !errors.Is(err, ErrNotFound) {
		t.Errorf("read no file: %v", err)
	}
	// Damaged contents never reach the project.
	hash := f.base["b"].hash
	if err := os.WriteFile(f.store.object(hash), []byte("bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Restore(0, "b", 1000, false); !errors.Is(err, ErrNotFound) || f.files()["b"] != "b2!" {
		t.Errorf("damaged: %v", err)
	}
	plain := history(t, Config{}, map[string]string{"a": "a"})
	if _, err := plain.Restore(0, "", 1000, false); !errors.Is(err, ErrNoStore) {
		t.Errorf("without a store: %v", err)
	}
}

func TestRestoreStaysInFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need a privilege")
	}
	f := history(t, kept(t), map[string]string{"sub/a": "one"})
	f.save("sub/a", "two!")
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "a"), []byte("private"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.remove("sub")
	f.see("sub/a")
	if err := os.Symlink(outside, filepath.Join(f.dir, "sub")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Restore(0, "", 1000, false); err == nil {
		t.Error("restored through a link")
	}
	if b, _ := os.ReadFile(filepath.Join(outside, "a")); string(b) != "private" {
		t.Errorf("outside: %q", b)
	}
}

func TestStorePlace(t *testing.T) {
	dir := t.TempDir()
	for _, bad := range []string{dir, filepath.Join(dir, "history")} {
		if _, err := Open(dir, Config{Dir: bad}); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	l, err := Open(dir, Config{Dir: filepath.Join(dir, ".trogon", "history")})
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(l.known) != 0 {
		t.Errorf("it records itself: %v", slices.Collect(maps.Keys(l.known)))
	}
	if _, err := Open(dir, Config{Dir: filepath.Join(dir, ".trogon", "history")}); !errors.Is(err, core.ErrInstanceLocked) {
		t.Errorf("two at once: %v", err)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestKeepsMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no executable bit")
	}
	f := history(t, kept(t), map[string]string{"run.sh": "echo"})
	p := filepath.Join(f.dir, "run.sh")
	if err := os.Chmod(p, 0o755); err != nil {
		t.Fatal(err)
	}
	seq := f.see("run.sh")
	f.remove("run.sh")
	f.restore(seq, "")
	if info, err := os.Stat(p); err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("%v, %v", info.Mode(), err)
	}
}

// The .meta file with the ID of an asset is written after the asset.
func TestRestoreKeepsID(t *testing.T) {
	f := history(t, kept(t), nil)
	added := f.save("rock.glb", "rock")
	f.save("rock.glb.meta", "id 1")
	f.save("rock.glb", "rock two")
	all := map[string]string{"rock.glb": "rock", "rock.glb.meta": "id 1"}
	f.restore(added, "rock.glb")
	f.want(all)
	f.remove("rock.glb")
	f.remove("rock.glb.meta")
	f.restore(added, "rock.glb")
	f.want(all)
	f.restore(added, "")
	f.want(all)
	if len(f.restore(0, "rock.glb")) != 2 {
		t.Error("the ID of a file that is gone stays")
	}
	f.want(map[string]string{})
}

func TestVersions(t *testing.T) {
	f := history(t, kept(t), map[string]string{"a": "one"})
	f.save("a", "two!")
	f.save("b", "b")
	f.remove("a")
	rows, err := f.Versions("a")
	if err != nil || len(rows) != 3 || rows[0].Change != Deleted || rows[1].Change != Edited || rows[2].Change != "" || rows[2].Seq != 0 || rows[2].Size != 3 {
		t.Errorf("%+v, %v", rows, err)
	}
}
