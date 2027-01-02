package document

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func TestEditorCrashRecovery(t *testing.T) {
	if runtime.GOOS == "windows" || runtime.GOOS == "js" {
		t.Skip("requires POSIX process kill status")
	}
	if root := os.Getenv("GOD3_TEST_CRASH_PROJECT"); root != "" {
		a := core.NewApp(store.NewPlugin())
		must(t, a.Start())
		kill := func() {
			p, err := os.FindProcess(os.Getpid())
			must(t, err)
			must(t, p.Kill())
			select {}
		}
		if os.Getenv("GOD3_TEST_REPLAY") == "yes" {
			_, err := OpenWithRecovery(a, root, "room.scene", Recovery{Replay: true, beforeApply: func(n int) {
				if n == 4 {
					kill()
				}
			}})
			t.Fatalf("did not interrupt record 4 (%v)", err)
		}
		d := openRoom(t, a, root, false)
		for i := 1; i <= 5; i++ {
			must(t, d.Edit("move", move(float32(i))))
		}
		b, err := d.Snapshot()
		must(t, err)
		must(t, os.WriteFile(filepath.Join(root, "expected"), b, 0600))
		must(t, os.WriteFile(filepath.Join(root, "hash"), []byte(strconv.FormatUint(d.World().StateHash(), 16)), 0600))
		kill()
	}
	a, root, _ := fixture(t)
	crash := func(mode string) {
		child := exec.Command(os.Args[0], "-test.run=^TestEditorCrashRecovery$")
		child.Env = append(os.Environ(), "GOD3_TEST_CRASH_PROJECT="+root, "GOD3_TEST_REPLAY="+mode)
		output, err := child.CombinedOutput()
		if err == nil || child.ProcessState == nil || child.ProcessState.ExitCode() != -1 {
			t.Fatalf("child %v, %s", err, output)
		}
	}
	crash("no")
	d := openRoom(t, a, root, true)
	got, err := d.Snapshot()
	must(t, err)
	want, err := os.ReadFile(filepath.Join(root, "expected"))
	must(t, err)
	hash, err := os.ReadFile(filepath.Join(root, "hash"))
	must(t, err)
	if string(hash) != strconv.FormatUint(d.World().StateHash(), 16) {
		t.Fatal("world hash changed on restart")
	}
	if !bytes.Equal(got, want) {
		t.Fatal("state after kill differs")
	}
	path := d.journal.path
	must(t, d.Close())
	original, err := os.ReadFile(path)
	must(t, err)
	for range 2 {
		crash("yes")
		_, err = Open(a, root, "room.scene", false)
		if !errors.Is(err, ErrRecovery) || !strings.Contains(err.Error(), "record 4") {
			t.Fatal(err)
		}
	}
	d, err = OpenWithRecovery(a, root, "room.scene", Recovery{Safe: true})
	must(t, err)
	if position(d) != 3 || !strings.Contains(d.RecoveryReport(), "record 4") {
		t.Fatal(position(d), d.RecoveryReport())
	}
	files, err := filepath.Glob(filepath.Join(filepath.Dir(path), "archive", "*.log"))
	must(t, err)
	if len(files) != 1 {
		t.Fatal(files)
	}
	b, err := os.ReadFile(files[0])
	must(t, err)
	if !bytes.Equal(b, original) {
		t.Fatal("missing archived records")
	}
	must(t, d.Edit("resume", move(8)))
	must(t, d.Close())
	if position(openRoom(t, a, root, true)) != 8 {
		t.Fatal("unsafe tail returned")
	}
}

func TestTornJournalTail(t *testing.T) {
	a, root, _ := fixture(t)
	d := openRoom(t, a, root, false)
	must(t, d.Edit("one", move(2)))
	must(t, d.Edit("two", move(3)))
	must(t, d.Close())
	path := d.journal.path
	must(t, os.Truncate(path, d.journal.end-15))
	if _, err := OpenWithRecovery(a, root, "room.scene", Recovery{Replay: true}); !errors.Is(err, ErrRecovery) {
		t.Fatal("expected torn tail on normal replay", err)
	}
	d, err := OpenWithRecovery(a, root, "room.scene", Recovery{Safe: true})
	must(t, err)
	if position(d) != 2 || !strings.Contains(d.RecoveryReport(), "Incomplete write") {
		t.Fatal(d.RecoveryReport())
	}
	must(t, d.Undo())
	if d.Dirty() {
		t.Fatal("bad recovery branch")
	}
}

func TestDiskFullAndOrphanRecovery(t *testing.T) {
	a, root, _ := fixture(t)
	d := openRoom(t, a, root, false)
	must(t, d.Edit("first", move(2)))
	d.journal.write = func(f *os.File, p []byte) (int, error) { n, _ := f.Write(p[:4]); return n, syscall.ENOSPC }
	for i := 3; i <= 6; i++ {
		if err := d.Edit("disk full", move(float32(i))); !errors.Is(err, syscall.ENOSPC) || !d.Dirty() {
			t.Fatal(err)
		}
	}
	if err := d.Save(); !errors.Is(err, syscall.ENOSPC) || !d.Dirty() {
		t.Fatal(err)
	}
	if d.PendingJournal() != 4 {
		t.Fatal(d.PendingJournal())
	}
	d.journal.write = nil
	must(t, d.RetryJournal())
	if d.PendingJournal() != 0 || !d.Dirty() {
		t.Fatal("retry moved save marker")
	}
	must(t, d.Close())
	name := filepath.Join("moved", "renamed.scene")
	dest := filepath.Join(root, name)
	must(t, os.MkdirAll(filepath.Dir(dest), 0700))
	must(t, os.Rename(d.path, dest))
	d, err := OpenWithRecovery(a, root, name, Recovery{From: "room.scene"})
	must(t, err)
	for i := 6; i >= 2; i-- {
		if position(d) != float32(i) || !d.Dirty() {
			t.Fatal("missing revision", i)
		}
		must(t, d.Undo())
	}
	if d.Dirty() {
		t.Fatal("base marker lost")
	}
	must(t, d.Close())
	if _, err = OpenWithRecovery(a, root, name, Recovery{From: "room.scene"}); err == nil {
		t.Fatal("overwrote newer history")
	}
}
