//go:build linux

package saves_test

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core/saves"
)

// child runs this test again in a process of its own, which plays in dir.
func child(t *testing.T, dir string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$")
	cmd.Env = append(os.Environ(), "SAVES_CHILD="+dir)
	cmd.Stderr = os.Stderr
	return cmd
}

func content(n int) string { return strings.Repeat(strconv.Itoa(n)+" ", 100_000) }

// TestCrash kills a game again and again while it saves. After each crash
// the newest save it had finished, or a later one, must load.
func TestCrash(t *testing.T) {
	if dir := os.Getenv("SAVES_CHILD"); dir != "" {
		s := open(t, saves.Config{Dir: dir})
		n := 0
		if got, err := s.Load("auto"); err == nil {
			n, _ = strconv.Atoi(got.Name)
		}
		for {
			n++
			if _, err := s.Save("auto", saves.Meta{Name: strconv.Itoa(n)}, []byte(content(n))); err != nil {
				t.Fatal(err)
			}
			fmt.Printf("saved %d\n", n)
		}
	}
	dir := t.TempDir()
	last := 0
	for i := range 15 {
		cmd := child(t, dir)
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		lines := bufio.NewScanner(out)
		if !lines.Scan() {
			t.Fatal("the child saved nothing")
		}
		time.AfterFunc(time.Duration(i)*3*time.Millisecond, func() { _ = cmd.Process.Kill() })
		for ok := true; ok; ok = lines.Scan() {
			if n, found := strings.CutPrefix(lines.Text(), "saved "); found {
				last, _ = strconv.Atoi(n)
			}
		}
		_ = cmd.Wait()
		s := open(t, saves.Config{Dir: dir})
		got, err := s.Load("auto")
		if err != nil {
			t.Fatal(err)
		}
		n, _ := strconv.Atoi(got.Name)
		if n < last || string(got.Payload) != content(n) {
			t.Fatalf("loaded save %d, the game had finished %d", n, last)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

// TestFullDisk saves in a process whose files cannot grow past a limit, so
// that the system stops a write in the middle as a full disk does.
func TestFullDisk(t *testing.T) {
	if dir := os.Getenv("SAVES_CHILD"); dir != "" {
		s := open(t, saves.Config{Dir: dir})
		save(t, s, "auto", "one")
		save(t, s, "auto", "two")
		signal.Ignore(syscall.SIGXFSZ)
		var old syscall.Rlimit
		if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &old); err != nil {
			t.Fatal(err)
		}
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: 4096, Max: old.Max}); err != nil {
			t.Fatal(err)
		}
		_, err := s.Save("auto", saves.Meta{}, make([]byte, 1<<20))
		if err2 := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &old); err2 != nil {
			t.Fatal(err2)
		}
		if !errors.Is(err, syscall.EFBIG) {
			t.Fatalf("the write gave %v", err)
		}
		if got, err := s.Load("auto"); err != nil || string(got.Payload) != "two" {
			t.Errorf("loaded %q, %v", got.Payload, err)
		}
		if got, err := s.LoadBackup("auto"); err != nil || string(got.Payload) != "one" {
			t.Errorf("backup %q, %v", got.Payload, err)
		}
		files, err := os.ReadDir(dir)
		if err != nil || len(files) != 3 { // the save, its backup and .engine
			t.Error("the failed write left", files, err)
		}
		save(t, s, "auto", "three")
		if got, err := s.LoadBackup("auto"); err != nil || string(got.Payload) != "two" {
			t.Errorf("backup after retry %q, %v", got.Payload, err)
		}
		return
	}
	if out, err := child(t, t.TempDir()).Output(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
