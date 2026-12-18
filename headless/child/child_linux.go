package child

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/trogonengine/core"
)

func run(ctx context.Context, c Command, l Limits) (Result, error) {
	cmd := exec.Command(c.Path, c.Args...)
	cmd.Dir, cmd.Env = c.Dir, c.Env
	// Its own process group, so one kill reaches everything it starts. The
	// death signal kills the child if the editor dies first (it is sent when
	// the forking thread exits; Go keeps its threads for the process's life
	// unless a goroutine exits locked to one).
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
	// The child writes straight into pipes this function drains, so no
	// os/exec copy goroutine holds Wait open after the child is reaped.
	outR, outW, err := os.Pipe()
	if err != nil {
		return Result{}, err
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		outR.Close()
		outW.Close()
		return Result{}, err
	}
	cmd.Stdout, cmd.Stderr = outW, errW
	start := time.Now()
	err = cmd.Start()
	outW.Close()
	errW.Close()
	if err != nil {
		outR.Close()
		errR.Close()
		return Result{}, err
	}
	pid := cmd.Process.Pid

	var drained sync.WaitGroup
	stdout, stderr := &capture{max: l.Output}, &capture{max: l.Output}
	for _, s := range []struct {
		r *os.File
		w *capture
	}{{outR, stdout}, {errR, stderr}} {
		drained.Go(func() {
			io.Copy(s.w, s.r)
			s.r.Close()
		})
	}

	k := &killer{pgid: pid}
	if err := limit(pid, l); err != nil {
		// Never run a child without the limits it asked for.
		k.kill(Canceled)
		cmd.Wait()
		syscall.Kill(-pid, syscall.SIGKILL) // anything it started meanwhile
		drained.Wait()
		return Result{}, err
	}
	done := make(chan struct{})
	var peak int64
	watched := make(chan struct{})
	monitor := core.NewTaskGroup(ctx, "child", func(*core.TaskError) { k.kill(Canceled) })
	if err := monitor.Go("watch", func(ctx context.Context) error {
		defer close(watched)
		peak = watch(ctx, pid, l, k, done)
		return nil
	}); err != nil {
		k.kill(Canceled)
		cmd.Wait()
		drained.Wait()
		return Result{}, errors.Join(err, monitor.Shutdown(0))
	}
	if runtime.GOMAXPROCS(0) == 1 {
		waitForExit(pid)
	}
	cmd.Wait() // the status is read from ProcessState below
	wall := time.Since(start)
	close(done)
	<-watched
	watchErr := monitor.Shutdown(0)
	// Kill what the child left in its group, so the pipes reach EOF. The
	// group outlives its reaped leader while any member lives; with none
	// left the kill finds nothing.
	syscall.Kill(-pid, syscall.SIGKILL)
	drained.Wait()

	ps := cmd.ProcessState
	r := Result{ExitCode: ps.ExitCode(), Wall: wall, CPU: ps.UserTime() + ps.SystemTime(), PeakRSS: peak,
		Stdout: stdout.output(), Stderr: stderr.output()}
	ws := ps.Sys().(syscall.WaitStatus)
	r.Reason = classify(ws, k.why(), r.CPU, l)
	if ws.Signaled() {
		r.Signal = ws.Signal().String()
	}
	return r, watchErr
}

// classify names why a child ended, given what the runner did to it.
func classify(ws syscall.WaitStatus, killed Reason, cpu time.Duration, l Limits) Reason {
	switch {
	case !ws.Signaled():
		if ws.ExitStatus() == 0 {
			return OK
		}
		return Failed
	case ws.Signal() == syscall.SIGKILL && killed != "":
		return killed
	case ws.Signal() == syscall.SIGXCPU,
		// RLIMIT_CPU's hard limit is a SIGKILL from the kernel; the child's
		// CPU time says it was that one. A quarter second covers the
		// difference between the kernel's check and the rusage figure.
		ws.Signal() == syscall.SIGKILL && l.CPU > 0 && cpu+time.Second/4 >= time.Duration(l.cpuSeconds())*time.Second:
		return KilledCPU
	}
	return Signaled
}

// limit applies the kernel-enforced limits to the started child.
func limit(pid int, l Limits) error {
	if l.Nice != 0 {
		// Niceness belongs to each thread on Linux, and PRIO_PROCESS only
		// changes the thread whose ID is pid. A child is already running
		// when this is called, so threads it has started (a Go program's
		// runtime threads, a compiler's workers) would keep niceness 0.
		// The child leads its own process group, and PRIO_PGRP changes
		// every thread of every process in it.
		if err := syscall.Setpriority(syscall.PRIO_PGRP, pid, l.Nice); err != nil && !errors.Is(err, syscall.ESRCH) {
			return err
		}
	}
	if l.CPU > 0 {
		s := l.cpuSeconds()
		if err := unix.Prlimit(pid, unix.RLIMIT_CPU, &unix.Rlimit{Cur: s, Max: s}, nil); err != nil && !errors.Is(err, syscall.ESRCH) {
			return err
		}
	}
	return nil
}

// killer kills a process group once and remembers why.
type killer struct {
	pgid   int
	mu     sync.Mutex
	reason Reason
}

func (k *killer) kill(r Reason) {
	k.mu.Lock()
	if k.reason == "" {
		k.reason = r
	}
	k.mu.Unlock()
	syscall.Kill(-k.pgid, syscall.SIGKILL)
}

func (k *killer) why() Reason {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.reason
}

// watch enforces the wall clock, the memory limit and cancellation until
// done is closed, and returns the child's peak resident bytes as last
// sampled.
//
// The peak comes from /proc, not from rusage: os/exec starts the child with
// vfork semantics (CLONE_VM), and exec(2) folds the address space it
// replaces, the parent's, into ru_maxrss, so for a child smaller than the
// editor ru_maxrss reports the editor.
func watch(ctx context.Context, pid int, l Limits, k *killer, done <-chan struct{}) (peak int64) {
	var deadline <-chan time.Time
	if l.Wall > 0 {
		t := time.NewTimer(l.Wall)
		defer t.Stop()
		deadline = t.C
	}
	var poll <-chan time.Time
	status, err := os.Open("/proc/" + strconv.Itoa(pid) + "/status")
	if err == nil { // else the child is already gone
		defer status.Close()
		t := time.NewTicker(l.Poll)
		defer t.Stop()
		poll = t.C
	}
	buf := make([]byte, 4096)
	sample := func() bool {
		rss, hwm := memory(status, buf)
		peak = max(peak, hwm)
		return l.Memory > 0 && rss > l.Memory
	}
	if status != nil {
		sample()
	}
	for {
		select {
		case <-done:
			return peak
		case <-ctx.Done():
			k.kill(Canceled)
			return peak
		case <-deadline:
			k.kill(KilledTime)
			return peak
		case <-poll:
			if sample() {
				k.kill(KilledMemory)
				return peak
			}
		}
	}
}

// memory reads the resident and peak resident bytes (VmRSS and VmHWM, in
// kB) from an open /proc/<pid>/status. Both are 0 once the process has
// exited.
func memory(f *os.File, buf []byte) (rss, hwm int64) {
	n, _ := f.ReadAt(buf, 0)
	for line := range bytes.Lines(buf[:n]) {
		var dst *int64
		switch {
		case bytes.HasPrefix(line, []byte("VmRSS:")):
			dst = &rss
		case bytes.HasPrefix(line, []byte("VmHWM:")):
			dst = &hwm
		default:
			continue
		}
		if f := bytes.Fields(line); len(f) == 3 {
			v, _ := strconv.ParseInt(string(f[1]), 10, 64)
			*dst = v << 10
		}
	}
	return rss, hwm
}

// With one Go processor, entering a blocking wait syscall can delay the
// frame timer until the runtime hands that processor to another thread.
// Park on the child's pidfd in the Go poller instead. Leave reaping and
// exit status to Cmd.Wait, which also handles kernels without pidfds.
func waitForExit(pid int) {
	fd, err := unix.PidfdOpen(pid, unix.PIDFD_NONBLOCK)
	if err != nil {
		return
	}
	f := os.NewFile(uintptr(fd), "child-pidfd")
	defer f.Close()
	conn, err := f.SyscallConn()
	if err != nil {
		return
	}
	_ = conn.Read(func(fd uintptr) bool {
		poll := [1]unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
		n, err := unix.Poll(poll[:], 0)
		return err != nil || n != 0
	})
}
