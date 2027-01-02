package diagnostics

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
)

// crashChildEnv names the report directory when the test binary runs as
// the crashing child of TestCrashReport.
const crashChildEnv = "GOD3_DIAG_CRASH_CHILD"

// TestCrashChild is the child process of TestCrashReport: a run whose
// system panics on frame 4. It does nothing unless crashChildEnv is set.
func TestCrashChild(t *testing.T) {
	dir := os.Getenv(crashChildEnv)
	if dir == "" {
		t.Skip("runs only as the child of TestCrashReport")
	}
	d := NewPlugin(Config{Dir: dir, FatalOutput: true, HitchThreshold: -1})
	others := &systemsPlugin{systems: map[core.Stage][]core.System{
		core.Update: {{Name: "game.boom", Run: func(c *core.SystemCtx) {
			if c.Time().Frame == 4 {
				panic(errors.New("boom: broken invariant"))
			}
		}}},
	}}
	app := core.NewApp(d, &rendererPlugin{r: &fakeRenderer{}}, others)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer d.ReportPanic()
	_ = (core.ManualDriver{Frames: 10}).Drive(t.Context(), app)
	t.Fatal("the run did not panic")
}

func TestCrashReport(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a subprocess")
	}
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestCrashChild$", "-test.count=1")
	cmd.Env = append(os.Environ(), crashChildEnv+"="+dir)
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() == 0 {
		t.Fatalf("child: err %v, want a non-zero exit; output:\n%s", err, out)
	}
	stderr := string(out)

	reports, _ := filepath.Glob(filepath.Join(dir, "crash-*.txt"))
	if len(reports) != 1 {
		t.Fatalf("crash reports %v; child output:\n%s", reports, stderr)
	}
	data, err := os.ReadFile(reports[0])
	if err != nil {
		t.Fatal(err)
	}
	report := string(data)
	for _, want := range []string{
		"trogon crash report",
		"panic: boom: broken invariant [*errors.errorString]",
		"frame 4, in Update",
		"== panicking goroutine ==",
		"diagnostics.TestCrashChild", // the stack names the panicking system's code
		"== build ==", "go1.",
		"== renderer caps ==", "Backend:null",
		"== last frames",
		"== all goroutines ==",
	} {
		if !strings.Contains(report, want) {
			t.Errorf("report lacks %q:\n%s", want, report)
		}
	}
	// Three frames finished before the panic.
	if !strings.Contains(report, "\n       3 ") {
		t.Errorf("report does not list frame 3:\n%s", report)
	}
	if !strings.Contains(stderr, "trogon crash report") || !strings.Contains(stderr, "diag: crash report: "+reports[0]) {
		t.Errorf("stderr lacks the report:\n%s", stderr)
	}

	// The runtime's own crash output went to the fatal file, which a clean
	// run would have removed.
	fatals, _ := filepath.Glob(filepath.Join(dir, "fatal-*.txt"))
	if len(fatals) != 1 {
		t.Fatalf("fatal outputs %v", fatals)
	}
	data, err = os.ReadFile(fatals[0])
	if err != nil {
		t.Fatal(err)
	}
	if fatal := string(data); !strings.Contains(fatal, "panic: boom: broken invariant") || !strings.Contains(fatal, "goroutine ") {
		t.Errorf("fatal output lacks the runtime's panic message:\n%s", fatal)
	}
}

func TestFatalOutputIsRemovedOnCleanShutdown(t *testing.T) {
	cfg := quietConfig(t)
	cfg.FatalOutput = true
	d := NewPlugin(cfg)
	app := core.NewApp(d)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	path := d.FatalOutputPath()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("fatal output file: %v", err)
	}
	if err := app.Shutdown(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("fatal output file still there after a clean shutdown: %v", err)
	}
}
