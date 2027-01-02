package core_test

import (
	"bufio"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
)

func skipWithoutLocks(t *testing.T) {
	if runtime.GOOS == "js" || runtime.GOOS == "wasip1" {
		t.Skip("no file locking on", runtime.GOOS)
	}
}

func TestInstanceLock(t *testing.T) {
	skipWithoutLocks(t)
	dir := t.TempDir()
	l, err := core.LockInstance(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.LockInstance(dir); !errors.Is(err, core.ErrInstanceLocked) {
		t.Fatalf("second lock in one process: %v", err)
	}
	if err := l.Unlock(); err != nil {
		t.Fatal(err)
	}
	if err := l.Unlock(); err != nil {
		t.Errorf("second Unlock: %v", err)
	}
	l2, err := core.LockInstance(dir)
	if err != nil {
		t.Fatalf("lock after unlock: %v", err)
	}
	_ = l2.Unlock()
}

// TestInstanceLockAcrossProcesses runs this test binary as a second engine
// instance: while it holds the lock this process cannot take it, and when
// it dies without unlocking, the lock is free.
func TestInstanceLockAcrossProcesses(t *testing.T) {
	skipWithoutLocks(t)
	if dir := os.Getenv("GOD3_LOCK_HELPER"); dir != "" {
		if _, err := core.LockInstance(dir); err != nil {
			os.Stdout.WriteString("error " + err.Error() + "\n")
			os.Exit(1)
		}
		os.Stdout.WriteString("locked\n")
		_, _ = bufio.NewReader(os.Stdin).ReadString('\n') // wait for the parent
		os.Exit(0)                                        // without Unlock: the OS must release it
	}
	if testing.Short() {
		t.Skip("starts a process")
	}
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestInstanceLockAcrossProcesses$")
	cmd.Env = append(os.Environ(), "GOD3_LOCK_HELPER="+dir)
	stdin, _ := cmd.StdinPipe()
	stdout, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	line, _ := bufio.NewReader(stdout).ReadString('\n')
	if strings.TrimSpace(line) != "locked" {
		_ = cmd.Process.Kill()
		t.Fatalf("helper said %q", line)
	}
	_, err := core.LockInstance(dir)
	if !errors.Is(err, core.ErrInstanceLocked) || !strings.Contains(err.Error(), "held by pid") {
		t.Errorf("lock held by another process: %v", err)
	}
	_ = stdin.Close()
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	l, err := core.LockInstance(dir)
	if err != nil {
		t.Fatalf("lock after the holder exited: %v", err)
	}
	_ = l.Unlock()
}
