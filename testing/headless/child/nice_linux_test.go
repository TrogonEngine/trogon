//go:build linux

package child

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestLimitNicesEveryThread checks that limit lowers the priority of every
// thread the child has already started, not only its main thread. The
// spin binary is a Go program, so its runtime has threads of its own by
// the time limit runs.
func TestLimitNicesEveryThread(t *testing.T) {
	cmd := exec.Command(bin.spin)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	t.Cleanup(func() {
		syscall.Kill(-pid, syscall.SIGKILL)
		cmd.Wait()
	})
	task := filepath.Join("/proc", strconv.Itoa(pid), "task")
	var tids []string
	for deadline := time.Now().Add(5 * time.Second); len(tids) < 2; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the child started %d threads, want at least 2", len(tids))
		}
		ents, err := os.ReadDir(task)
		if err != nil {
			t.Fatal(err)
		}
		tids = tids[:0]
		for _, e := range ents {
			tids = append(tids, e.Name())
		}
	}
	if err := limit(pid, Limits{Nice: 10}); err != nil {
		t.Fatal(err)
	}
	for _, tid := range tids {
		data, err := os.ReadFile(filepath.Join(task, tid, "stat"))
		if err != nil {
			t.Fatal(err)
		}
		// The command name in field 2 may hold spaces, so count the
		// fields after its closing parenthesis: niceness is field 19.
		rest := strings.Fields(string(data[strings.LastIndexByte(string(data), ')')+1:]))
		if nice := rest[16]; nice != "10" {
			t.Errorf("thread %s has niceness %s, want 10", tid, nice)
		}
	}
}
