//go:build linux

package child

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// The test programs under testdata, built once by TestMain through Build.
var bin struct{ dir, spin, hog, behave string }

func TestMain(m *testing.M) {
	code := func() int {
		dir, err := os.MkdirTemp("", "child-test-")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer os.RemoveAll(dir)
		bin.dir = dir
		var wg sync.WaitGroup
		errs := make([]error, 3)
		for i, p := range []struct {
			name string
			dst  *string
		}{{"spin", &bin.spin}, {"hog", &bin.hog}, {"behave", &bin.behave}} {
			*p.dst = filepath.Join(dir, p.name)
			wg.Go(func() {
				r, err := Build(context.Background(), BuildSpec{Package: "./testdata/" + p.name, Output: *p.dst}, BuildLimits)
				if err == nil && !r.OK() {
					err = fmt.Errorf("build %s: %s\n%s", p.name, r, r.Stderr)
				}
				errs[i] = err
			})
		}
		wg.Wait()
		if err := errors.Join(errs...); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return m.Run()
	}()
	os.Exit(code)
}

// TestRunawayBuildKilled is the M5.5 gate: a runaway child is killed at its
// CPU, wall-clock or memory limit, with the matching reason, while a 60 Hz
// frame loop in this process keeps its p99 frame time.
//
// The frame loop is a stand-in for the editor's: the trogon module cannot
// import the editor, so a goroutine ticks at 60 Hz, does a fixed CPU pass
// over vertex data with a scratch allocation (the shape of the editor's
// CPU overlay pass), and records each frame from its tick to the end of
// its work, wake-up latency included. waterworks/cmd/editor repeats the
// check with the editor's real frame.
func TestRunawayBuildKilled(t *testing.T) {
	q := NewQueue()
	base := runFrames(func() { time.Sleep(time.Second) })

	const mem = 256 << 20
	cases := []struct {
		name  string
		job   Job
		want  Reason
		check func(Result) error
	}{
		{"cpu", Job{Binary: bin.spin, Limits: Limits{CPU: time.Second, Wall: 20 * time.Second, Nice: 10}}, KilledCPU,
			func(r Result) error {
				return within("CPU time", r.CPU, time.Second-50*time.Millisecond, time.Second+300*time.Millisecond)
			}},
		{"wall", Job{Binary: bin.spin, Limits: Limits{Wall: 500 * time.Millisecond, Nice: 10}}, KilledTime,
			func(r Result) error {
				return within("wall time", r.Wall, 500*time.Millisecond, 1500*time.Millisecond)
			}},
		{"memory", Job{Binary: bin.hog, Limits: Limits{Memory: mem, CPU: 20 * time.Second, Wall: 20 * time.Second, Nice: 10}}, KilledMemory,
			func(r Result) error {
				if r.PeakRSS < mem || r.PeakRSS > mem+mem/2 {
					return fmt.Errorf("peak RSS %d MiB, want %d to %d MiB", r.PeakRSS>>20, mem>>20, (mem+mem/2)>>20)
				}
				return nil
			}},
	}
	var errs []error
	load := runFrames(func() {
		for _, c := range cases {
			rep, err := q.Do(t.Context(), c.job)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", c.name, err))
				continue
			}
			r := rep.Run
			t.Logf("%s: %s (queued %s)", c.name, r, rep.Queued)
			if r.Reason != c.want || !r.Reason.Killed() || r.Signal != "killed" || r.ExitCode != -1 || r.PeakRSS <= 0 {
				errs = append(errs, fmt.Errorf("%s: %s signal=%q, want reason %s by SIGKILL\nstderr: %s", c.name, r, r.Signal, c.want, r.Stderr))
			} else if err := c.check(*r); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", c.name, err))
			}
		}
	})
	for _, err := range errs {
		t.Error(err)
	}

	bp, lp := p99(base), p99(load)
	budget := 2*bp + 4*time.Millisecond
	t.Logf("frame p99: baseline %s over %d frames, with runaway children %s over %d frames (budget %s)",
		bp, len(base), lp, len(load), budget)
	if lp > budget {
		t.Errorf("frame p99 %s with runaway children exceeds %s (2 x baseline %s + 4 ms)", lp, budget, bp)
	}
	if len(load) < 60 {
		t.Errorf("only %d frames while the children ran", len(load))
	}
}

func within(what string, got, lo, hi time.Duration) error {
	if got < lo || got > hi {
		return fmt.Errorf("%s %s, want %s to %s", what, got, lo, hi)
	}
	return nil
}

// runFrames runs a 60 Hz frame loop while during runs and returns each
// frame's time from its tick to the end of its work.
func runFrames(during func()) []time.Duration {
	stop, done := make(chan struct{}), make(chan []time.Duration)
	go func() {
		verts := make([]float32, 1<<15)
		for i := range verts {
			verts[i] = float32(i % 97)
		}
		var times []time.Duration
		tick := time.NewTicker(time.Second / 60)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				done <- times
				return
			case at := <-tick.C:
				frameWork(verts)
				times = append(times, time.Since(at))
			}
		}
	}()
	during()
	close(stop)
	return <-done
}

// sink keeps frameWork's result live.
var sink float32

// frameWork is a fixed CPU pass: transform the vertices by a matrix eight
// times and fill a 64 KiB scratch buffer.
func frameWork(v []float32) {
	m := [16]float32{.9, .1, 0, 0, -.1, .9, 0, 0, 0, 0, 1, 0, .01, .02, .03, 1}
	var s float32
	for range 8 {
		for i := 0; i+4 <= len(v); i += 4 {
			x, y, z, w := v[i], v[i+1], v[i+2], v[i+3]
			v[i] = m[0]*x + m[4]*y + m[8]*z + m[12]*w
			v[i+1] = m[1]*x + m[5]*y + m[9]*z + m[13]*w
			v[i+2] = m[2]*x + m[6]*y + m[10]*z + m[14]*w
			v[i+3] = 1
			s += v[i]
		}
	}
	scratch := make([]byte, 64<<10)
	for i := range scratch {
		scratch[i] = byte(i)
	}
	sink = s + float32(scratch[int(math.Abs(float64(s)))%len(scratch)])
}

// p99 is the nearest-rank 99th percentile.
func p99(d []time.Duration) time.Duration {
	if len(d) == 0 {
		return 0
	}
	s := slices.Sorted(slices.Values(d))
	return s[(len(s)*99+99)/100-1]
}

func behave(t *testing.T, l Limits, args ...string) Result {
	t.Helper()
	r, err := Run(t.Context(), Command{Path: bin.behave, Args: args}, l)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestPassingChild(t *testing.T) {
	r := behave(t, ScenarioLimits, "exit", "0")
	if !r.OK() || r.ExitCode != 0 || r.Signal != "" || string(r.Stdout.Data) != "out\n" || r.Stderr.String() != "err\n" {
		t.Fatalf("%s stdout=%q stderr=%q", r, r.Stdout, r.Stderr)
	}
	if r.Wall <= 0 || r.Reason.Killed() {
		t.Fatal(r)
	}
	r = behave(t, Limits{}, "exit", "3")
	if r.Reason != Failed || r.ExitCode != 3 || r.OK() {
		t.Fatal(r)
	}
}

func TestBuildFailed(t *testing.T) {
	out := filepath.Join(bin.dir, "broken")
	r, err := Build(t.Context(), BuildSpec{Package: "./testdata/broken", Output: out}, BuildLimits)
	if err != nil {
		t.Fatal(err)
	}
	if r.Reason != BuildFailed || r.ExitCode == 0 || !strings.Contains(r.Stderr.String(), "cannot use") {
		t.Fatalf("%s\n%s", r, r.Stderr)
	}
	if _, err := os.Stat(out); err == nil {
		t.Fatal("a failed build wrote a binary")
	}

	// Through the queue, with the compiler's output capped.
	lim := BuildLimits
	lim.Output = 16
	rep, err := NewQueue().Do(t.Context(), Job{Build: &BuildSpec{Package: "./testdata/broken", Output: out}, BuildLimits: lim})
	if err != nil {
		t.Fatal(err)
	}
	if rep.OK() || rep.Reason() != BuildFailed || rep.Run != nil || len(rep.Build.Stderr.Data) != 16 || rep.Build.Stderr.Dropped == 0 {
		t.Fatalf("%+v %q", rep, rep.Build.Stderr)
	}
	if s := rep.Build.Stderr.String(); !strings.HasSuffix(s, " more bytes dropped]") {
		t.Fatalf("%q", s)
	}
}

func TestBuildKilled(t *testing.T) {
	r, err := Build(t.Context(), BuildSpec{Package: "./testdata/behave", Output: filepath.Join(bin.dir, "late"), Flags: []string{"-a"}},
		Limits{Wall: 50 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if r.Reason != KilledTime {
		t.Fatal(r)
	}
}

func TestOutputCap(t *testing.T) {
	r := behave(t, Limits{Output: 1000}, "print", "100000")
	if !r.OK() || len(r.Stdout.Data) != 1000 || r.Stdout.Dropped != 99000 {
		t.Fatal(r, len(r.Stdout.Data), r.Stdout.Dropped)
	}
	if !strings.HasSuffix(r.Stdout.String(), "\n[99000 more bytes dropped]") {
		t.Fatal(r.Stdout.String()[1000:])
	}
}

// TestGroupKilled checks that a kill reaches what the child started.
func TestGroupKilled(t *testing.T) {
	r := behave(t, Limits{Wall: 500 * time.Millisecond}, "fork")
	if r.Reason != KilledTime {
		t.Fatal(r, r.Stderr)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(r.Stdout.Data)))
	if err != nil {
		t.Fatalf("no grandchild pid in %q", r.Stdout.Data)
	}
	for deadline := time.Now().Add(2 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
		// Gone, or a zombie waiting for its new parent to reap it.
		if err != nil || strings.Contains(string(stat), ") Z ") {
			return
		}
		if time.Now().After(deadline) {
			syscall.Kill(pid, syscall.SIGKILL)
			t.Fatalf("grandchild %d survived the group kill: %s", pid, stat)
		}
	}
}

// A process that left the child's group survives the kill and holds the pipes
// open. Run returns all the same, with what was written until then.
func TestSurvivorDoesNotBlock(t *testing.T) {
	for _, tt := range []struct {
		name, sleep string
		want        Reason
	}{{"passed", "0s", OK}, {"killed", "30s", KilledTime}} {
		t.Run(tt.name, func(t *testing.T) {
			start := time.Now()
			r := behave(t, Limits{Wall: time.Second}, "leave", tt.sleep)
			took := time.Since(start)
			pid, err := strconv.Atoi(strings.TrimSpace(string(r.Stdout.Data)))
			if err != nil {
				t.Fatalf("no pid in %q", r.Stdout.Data)
			}
			defer syscall.Kill(pid, syscall.SIGKILL)
			if r.Reason != tt.want || took > 4*time.Second {
				t.Fatalf("%s after %s, want %s", r, took, tt.want)
			}
		})
	}
}

func TestCancel(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	r, err := Run(ctx, Command{Path: bin.behave, Args: []string{"sleep", "30s"}}, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if r.Reason != Canceled || !r.Reason.Killed() || r.Wall > 5*time.Second {
		t.Fatal(r)
	}
	if _, err := Run(ctx, Command{Path: bin.behave}, Limits{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("run after cancel:", err)
	}
}

func TestSignaled(t *testing.T) {
	r := behave(t, Limits{}, "term")
	if r.Reason != Signaled || r.Signal != "terminated" || r.ExitCode != -1 || r.Reason.Killed() {
		t.Fatal(r, r.Signal)
	}
}

func TestStartErrors(t *testing.T) {
	if _, err := Run(t.Context(), Command{Path: filepath.Join(bin.dir, "missing")}, Limits{}); err == nil {
		t.Fatal("started a missing binary")
	}
	if os.Geteuid() != 0 {
		// Raising priority needs privilege, so the limits cannot be applied.
		if _, err := Run(t.Context(), Command{Path: bin.behave, Args: []string{"sleep", "10s"}}, Limits{Nice: -5}); err == nil {
			t.Fatal("negative niceness applied without privilege")
		}
	}
	if _, err := NewQueue().Do(t.Context(), Job{Binary: filepath.Join(bin.dir, "missing")}); err == nil {
		t.Fatal("queue started a missing binary")
	}
	if _, err := NewQueue().Do(t.Context(), Job{Build: &BuildSpec{Package: "./testdata/behave", Output: bin.dir, Go: filepath.Join(bin.dir, "missing")}}); err == nil {
		t.Fatal("queue started a missing go command")
	}
}

func TestQueue(t *testing.T) {
	q := NewQueue()
	job := Job{Binary: bin.behave, Args: []string{"sleep", "300ms"}, Limits: ScenarioLimits}
	var reps [2]Report
	var wg sync.WaitGroup
	for i := range reps {
		wg.Go(func() {
			var err error
			if reps[i], err = q.Do(t.Context(), job); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	first, second := min(reps[0].Queued, reps[1].Queued), max(reps[0].Queued, reps[1].Queued)
	if !reps[0].OK() || !reps[1].OK() || first > 100*time.Millisecond || second < 250*time.Millisecond {
		t.Fatalf("queued %s and %s; want one at once and one after the other's 300 ms", first, second)
	}

	// A job waiting for the queue gives up when its context ends.
	hold := make(chan struct{})
	go func() {
		q.Do(t.Context(), Job{Binary: bin.behave, Args: []string{"sleep", "200ms"}})
		close(hold)
	}()
	time.Sleep(50 * time.Millisecond)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if rep, err := q.Do(ctx, job); !errors.Is(err, context.DeadlineExceeded) || rep.Run != nil || rep.Reason() != Canceled {
		t.Fatal(rep, err)
	}
	<-hold

	// Build then run, with an extra environment.
	rep, err := q.Do(t.Context(), Job{
		Build:  &BuildSpec{Package: "./testdata/behave", Output: filepath.Join(bin.dir, "behave2"), Env: []string{"CGO_ENABLED=0"}},
		Args:   []string{"exit", "0"},
		Limits: ScenarioLimits, BuildLimits: BuildLimits,
	})
	if err != nil || !rep.OK() || rep.Build == nil || rep.Run == nil || rep.Loop() < rep.Build.Wall+rep.Run.Wall {
		t.Fatal(rep, err)
	}
	t.Logf("build and run: loop %s (build %s, run %s), queued %s", rep.Loop(), rep.Build.Wall, rep.Run.Wall, rep.Queued)
}

func TestClassify(t *testing.T) {
	cpu := Limits{CPU: 1500 * time.Millisecond} // rounds up to 2 s
	for _, c := range []struct {
		ws     syscall.WaitStatus
		killed Reason
		cpu    time.Duration
		l      Limits
		want   Reason
	}{
		{0, "", 0, Limits{}, OK},
		{1 << 8, "", 0, Limits{}, Failed},
		{syscall.WaitStatus(syscall.SIGKILL), KilledMemory, 0, Limits{}, KilledMemory},
		{syscall.WaitStatus(syscall.SIGXCPU), "", 0, Limits{}, KilledCPU},
		{syscall.WaitStatus(syscall.SIGKILL), "", 2 * time.Second, cpu, KilledCPU},
		{syscall.WaitStatus(syscall.SIGKILL), "", time.Second, cpu, Signaled},    // under the limit: the OOM killer, say
		{syscall.WaitStatus(syscall.SIGKILL), "", time.Hour, Limits{}, Signaled}, // no CPU limit set
		{syscall.WaitStatus(syscall.SIGTERM), KilledTime, 0, Limits{}, Signaled}, // not the runner's signal
	} {
		if got := classify(c.ws, c.killed, c.cpu, c.l); got != c.want {
			t.Errorf("classify(%#x, %q, %s) = %s, want %s", int(c.ws), c.killed, c.cpu, got, c.want)
		}
	}
}
