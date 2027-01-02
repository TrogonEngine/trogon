package diagnostics

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

const bundleChildEnv = "GOD3_DIAG_BUNDLE_CHILD"

// TestCrashBundleChild is the child of TestCrashBundle: a release-style
// run with bundles, a log and a replay header, whose system panics.
func TestCrashBundleChild(t *testing.T) {
	dir := os.Getenv(bundleChildEnv)
	if dir == "" {
		t.Skip("runs only as the child of TestCrashBundle")
	}
	home, _ := os.UserHomeDir()
	log, err := OpenLogFile(dir, "game", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(log, "level=INFO msg=\"settings loaded\" path=%s/.config/game/settings.json user=%s\n", home, os.Getenv("USER"))
	d := NewPlugin(Config{
		Dir: dir, FatalOutput: true, HitchThreshold: -1, FlightTrace: true,
		Bundles: true, Redact: true, Version: "v0.6.0-test",
		LogTail:      func() []byte { return log.Tail(64 << 10) },
		ReplayHeader: func() []byte { return []byte("seed 42\ntick 4\nsave " + home + "/.local/share/game/auto.sav\n") },
	})
	others := &systemsPlugin{systems: map[core.Stage][]core.System{
		core.Update: {{Name: "game.boom", Run: func(c *core.SystemCtx) {
			if c.Time().Frame == 4 {
				panic(fmt.Errorf("boom in %s/project", home))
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

// TestCrashBundle: a panic writes one folder with the crash output, log
// tail, flight trace, build info with the version and the replay header
// (§13 M6.2).
func TestCrashBundle(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a subprocess")
	}
	dir, home := t.TempDir(), t.TempDir()
	runBundleChild(t, dir, home, "tester")
	bundles, _ := filepath.Glob(filepath.Join(dir, "crash-*"))
	if len(bundles) != 1 {
		t.Fatalf("bundles %v", bundles)
	}
	b := bundles[0]
	for name, want := range map[string]string{
		BundleReport:       "boom in ~/project",
		BundleBuild:        "version v0.6.0-test",
		BundleLogTail:      "settings loaded",
		BundleReplayHeader: "seed 42",
	} {
		data, err := os.ReadFile(filepath.Join(b, name))
		if err != nil || !strings.Contains(string(data), want) {
			t.Errorf("%s: %v, want %q in:\n%.400s", name, err, want, data)
		}
	}
	if st, err := os.Stat(filepath.Join(b, BundleTrace)); err != nil || st.Size() == 0 {
		t.Errorf("flight trace: %v", err)
	}
	if fatal, _ := filepath.Glob(filepath.Join(dir, "fatal-*")); len(fatal) != 1 {
		t.Errorf("fatal output folders %v; the panic ended the process, so it stays", fatal)
	}
}

func runBundleChild(t *testing.T, dir, home, user string) []byte {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestCrashBundleChild$", "-test.count=1")
	cmd.Env = append(os.Environ(), bundleChildEnv+"="+dir, "HOME="+home, "USER="+user, "LOGNAME="+user)
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() == 0 {
		t.Fatalf("child: err %v, want a non-zero exit; output:\n%s", err, out)
	}
	return out
}

// TestCrashBundleRedactsHome: no text file of a bundle, and nothing the
// crash prints, holds the home directory or the user name (§15.19).
func TestCrashBundleRedactsHome(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a subprocess")
	}
	dir := t.TempDir()
	home := filepath.Join(t.TempDir(), "home", "marisol")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	out := runBundleChild(t, dir, home, "marisol")
	bundles, _ := filepath.Glob(filepath.Join(dir, "crash-*"))
	if len(bundles) != 1 {
		t.Fatalf("bundles %v", bundles)
	}
	files, _ := filepath.Glob(filepath.Join(bundles[0], "*.txt"))
	if len(files) < 4 {
		t.Fatalf("bundle files %v", files)
	}
	for _, f := range append(files, "(stderr)") {
		data := out
		if f != "(stderr)" {
			data, _ = os.ReadFile(f)
		}
		before, _, found := bytes.Cut(data, []byte("\n== all goroutines =="))
		if !found {
			before = data
		}
		if f == "(stderr)" {
			// The child's own test output names the temporary directory.
			before = bytes.ReplaceAll(before, []byte(dir), nil)
		}
		for _, secret := range []string{home, "marisol"} {
			if bytes.Contains(before, []byte(secret)) {
				t.Errorf("%s holds %q", filepath.Base(f), secret)
			}
		}
	}
	if data, _ := os.ReadFile(filepath.Join(bundles[0], BundleReplayHeader)); !bytes.Contains(data, []byte("save ~/.local/share/game/auto.sav")) {
		t.Errorf("replay header not redacted to ~: %s", data)
	}
}

const fatalChildEnv = "GOD3_DIAG_FATAL_CHILD"

// fatalConfig is the setup of a release game that dies in a way ReportPanic
// does not see.
func fatalConfig(dir string) Config {
	return Config{Dir: dir, FatalOutput: true, Bundles: true, Redact: true, KeepBundles: 2, HitchThreshold: -1}
}

// TestFatalBundleChild is the child of TestFatalBundles.
func TestFatalBundleChild(t *testing.T) {
	dir := os.Getenv(fatalChildEnv)
	if dir == "" {
		t.Skip("runs only as the child of TestFatalBundles")
	}
	if err := core.NewApp(NewPlugin(fatalConfig(dir))).Start(); err != nil {
		t.Fatal(err)
	}
	go func() { panic(errors.New("cannot open " + os.Getenv("HOME") + "/saves/x")) }()
	select {}
}

// TestFatalBundles: the runtime's crash output is redacted at the next start
// and before an upload, and no more than KeepBundles stay.
func TestFatalBundles(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a subprocess")
	}
	dir := t.TempDir()
	home := filepath.Join(t.TempDir(), "marisol")
	t.Setenv("HOME", home)
	t.Setenv("USER", "marisol")
	for range 4 {
		cmd := exec.Command(os.Args[0], "-test.run=^TestFatalBundleChild$", "-test.count=1")
		cmd.Env = append(os.Environ(), fatalChildEnv+"="+dir)
		if out, err := cmd.CombinedOutput(); err == nil {
			t.Fatalf("the child lived:\n%s", out)
		}
	}
	cfg := fatalConfig(dir)
	sent := ""
	cfg.Upload = func(dir string) error {
		b, err := os.ReadFile(filepath.Join(dir, BundleFatalOutput))
		sent = string(b)
		return err
	}
	d := NewPlugin(cfg)
	check := func(what, text string) {
		t.Helper()
		if !strings.Contains(text, "panic: cannot open ~/saves/x") || strings.Contains(text, "marisol") {
			t.Errorf("%s:\n%s", what, text)
		}
	}
	if err := d.Upload(d.Bundles()[0]); err != nil {
		t.Fatal(err)
	}
	check("uploaded without a start", sent)

	app := core.NewApp(d)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	got := d.Bundles()
	if len(got) != 2 {
		t.Errorf("%d bundles, want the 2 newest: %v", len(got), got)
	}
	for _, b := range got {
		text, err := os.ReadFile(filepath.Join(b, BundleFatalOutput))
		if err != nil {
			t.Fatal(err)
		}
		check("after a start", string(text))
	}
}

func TestRedactPersonal(t *testing.T) {
	for _, c := range []struct{ in, home, user, want string }{
		{"/home/ana/x and /home/ana", "/home/ana", "ana", "~/x and ~"},
		{"user ana; banana; ana_b; ana.", "/home/ana", "ana", "user <user>; banana; ana_b; <user>."},
		{"c:/Users/Al/x", "c:/Users/Al", "Al", "~/x"},
		{`C:\Users\Al\x`, `C:\Users\Al`, "Al", `~\x`},
		{`path="C:\\Users\\maria\\x.json"`, `C:\Users\maria`, "Maria Silva", `path="~\\x.json"`},
		{"\tC:/Users/maria/game/main.go:12", `C:\Users\maria`, "Maria Silva", "\t~/game/main.go:12"},
		{`C:\\Users\\Al\\x and C:/Users/Al`, `C:\Users\Al\`, "Al", `~\\x and ~`},
		{"/home/user/x of <user> and user", "/home/user", "user", "~/x of <user> and <user>"},
		{"nothing", "", "", "nothing"},
		{"/home/ana/", "/home/ana/", "", "~/"},
	} {
		if got := RedactPersonal(c.in, c.home, c.user); got != c.want {
			t.Errorf("RedactPersonal(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestCrashBundlesCapped: only the newest bundles are kept.
func TestRetentionRequiresOwnedBundle(t *testing.T) {
	dir := t.TempDir()
	sentinel := filepath.Join(dir, "crash-20250101-120000.000-f1-p1", "other.txt")
	if err := writeFile(sentinel, []byte("unrelated")); err != nil {
		t.Fatal(err)
	}
	p := NewPlugin(Config{Dir: dir, Bundles: true, KeepBundles: 1})
	p.cfg = p.cfg.withDefaults()
	at := time.Now()
	for i := range 2 {
		if _, err := p.saveReport(reportBase("device-lost", at, uint64(i)), "report"); err != nil {
			t.Fatal(err)
		}
	}
	if got := p.Bundles(); len(got) != 1 || filepath.Base(got[0]) != reportBase("device-lost", at, 1) {
		t.Fatalf("wrong bundles retained: %v", got)
	}
	if _, err := os.Stat(sentinel); err != nil {
		t.Fatal(err)
	}
}

func TestCrashBundlesCapped(t *testing.T) {
	dir := t.TempDir()
	p := NewPlugin(Config{Dir: dir, Bundles: true, KeepBundles: 3})
	p.cfg = p.cfg.withDefaults()
	at := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	var last string
	for i := range 6 {
		last = reportBase("crash", at.Add(time.Duration(i)*time.Second), uint64(i))
		if _, err := p.saveReport(last, "report"); err != nil {
			t.Fatal(err)
		}
	}
	got := p.Bundles()
	if len(got) != 3 || filepath.Base(got[0]) != last {
		t.Fatalf("kept %v", got)
	}
	if hitch := filepath.Join(dir, "hitch-20261214-100000.000-f1-p1.json"); writeFile(hitch, []byte("{}")) != nil || len(p.Bundles()) != 3 {
		t.Fatal("a hitch report counted as a bundle")
	}
}

// TestConsentOnlyWithUploadHook: without an upload hook nothing asks.
func TestConsentOnlyWithUploadHook(t *testing.T) {
	if NewPlugin(Config{}).ConsentNeeded() {
		t.Fatal("consent asked without an upload hook")
	}
	var sent string
	p := NewPlugin(Config{Upload: func(dir string) error { sent = dir; return nil }})
	if !p.ConsentNeeded() {
		t.Fatal("no consent asked with an upload hook")
	}
	if err := p.Upload("/b"); err != nil || sent != "/b" {
		t.Fatal(err, sent)
	}
}

// TestReleaseLogRotation: the log keeps at most 3 files of 5 MiB, the
// newest last written, and its tail reaches into the previous file.
func TestReleaseLogRotation(t *testing.T) {
	dir := t.TempDir()
	l, err := OpenLogFile(dir, "game", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	line := bytes.Repeat([]byte("x"), 1023)
	line = append(line, '\n')
	for i := range 20 << 10 { // 20 MiB of 1 KiB lines
		line[0] = byte('a' + i%26)
		if _, err := l.Write(line); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := l.Write([]byte("last line\n")); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*"))
	var total int64
	for _, f := range files {
		st, _ := os.Stat(f)
		if st.Size() > DefaultLogBytes {
			t.Errorf("%s is %d bytes", f, st.Size())
		}
		total += st.Size()
	}
	if len(files) != DefaultLogFiles || total > DefaultLogFiles*DefaultLogBytes {
		t.Fatalf("%d files, %d bytes: %v", len(files), total, files)
	}
	if tail := l.Tail(4096); !bytes.HasSuffix(tail, []byte("last line\n")) || len(tail) != 4096 {
		t.Fatalf("tail %d bytes ending %q", len(tail), tail[max(len(tail)-12, 0):])
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	// A new launch appends to the newest file.
	l, err = OpenLogFile(dir, "game", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if _, err := l.Write([]byte("next launch\n")); err != nil {
		t.Fatal(err)
	}
	if tail := l.Tail(64); !bytes.Contains(tail, []byte("last line\nnext launch\n")) {
		t.Fatalf("tail %q", tail)
	}
}

// A log that cannot open its next file, or that is closed, keeps the files it
// has, however often it is written to.
func TestLogKeepsItsFiles(t *testing.T) {
	dir := t.TempDir()
	l, err := OpenLogFile(dir, "game", 10, 3)
	if err != nil {
		t.Fatal(err)
	}
	write := func(s string) error { _, err := l.Write([]byte(s)); return err }
	files := func() (all string) {
		for i := range 3 {
			b, _ := os.ReadFile(l.path(i))
			all += string(b) + "|"
		}
		return all
	}
	for _, s := range []string{"first....", "second...", "third...."} {
		if err := write(s); err != nil {
			t.Fatal(err)
		}
	}
	// A folder in the place of the next file cannot be opened for writing.
	if err := l.rotate(); err != nil {
		t.Fatal(err)
	}
	l.f.Close()
	l.f = nil
	if err := errors.Join(os.Remove(l.Path()), os.Mkdir(l.Path(), 0o700)); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		if write("lost") == nil {
			t.Fatal("wrote to a folder")
		}
	}
	if err := os.Remove(l.Path()); err != nil {
		t.Fatal(err)
	}
	if got := files(); got != "|third....|second...|" {
		t.Errorf("after failed writes the files are %q", got)
	}
	if err := write("fourth..."); err != nil {
		t.Fatal(err)
	}
	want := "fourth...|third....|second...|"
	if got := files(); got != want {
		t.Errorf("the log goes on with %q, want %q", got, want)
	}
	for range 2 {
		if err := l.Close(); err != nil {
			t.Fatal(err)
		}
		if err := write("late"); !errors.Is(err, os.ErrClosed) {
			t.Errorf("a write after Close: %v", err)
		}
	}
	if got := files(); got != want {
		t.Errorf("after Close the files are %q, want %q", got, want)
	}
}

// A shift that fails halfway leaves a free place. Trying again fills it and
// does not drop another file.
func TestLogShiftGoesOn(t *testing.T) {
	dir := t.TempDir()
	l, err := OpenLogFile(dir, "game", 10, 4)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if _, err := l.Write([]byte("newest...")); err != nil {
		t.Fatal(err)
	}
	for _, i := range []int{2, 3} {
		if err := os.WriteFile(l.path(i), []byte{byte('0' + i)}, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := l.Write([]byte("next.....")); err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"next.....", "newest...", "2", "3"} {
		if b, _ := os.ReadFile(l.path(i)); string(b) != want {
			t.Errorf("file %d is %q, want %q", i, b, want)
		}
	}
}
