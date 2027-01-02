package diagnostics

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/perf"
)

// ReportPanic writes a crash report for a panic and lets the panic go on.
// Defer it directly in whatever calls the frame halves, on the goroutine
// that calls them:
//
//	defer diagPlugin.ReportPanic()
//	err := driver.Drive(ctx, app)
//
// If the goroutine is panicking, ReportPanic recovers, writes the report
// (panic value, the panicking stack, build info, the frame and stage, the
// last frames, the renderer's caps, every goroutine's stack, and the
// flight-recorder trace) to a file in the report directory and to
// [Config.Stderr], and panics again with the same value. The process then
// ends as an unrecovered panic does, with a non-zero exit status, and the
// plugin itself never calls os.Exit. If the goroutine is not panicking,
// ReportPanic does nothing.
func (p *Plugin) ReportPanic() {
	r := recover()
	if r == nil {
		return
	}
	p.writeCrash(r, debug.Stack())
	panic(r)
}

// writeCrash writes the crash report for panic value v raised with stack.
func (p *Plugin) writeCrash(v any, stack []byte) {
	at := time.Now()
	frame := p.hb.frame.Load()
	base := reportBase("crash", at, frame)
	tracePath, _ := p.writeFlightTrace(base)

	var b strings.Builder
	fmt.Fprintf(&b, "trogon crash report\n\npanic: %v [%T]\n", v, v)
	if err, ok := v.(error); ok {
		writeWrapped(&b, err)
	}
	fmt.Fprintf(&b, "frame %d, in %s\n", frame, p.stageName())
	b.WriteString("\n== panicking goroutine ==\n")
	b.Write(stack)
	p.writeContext(&b, at, tracePath)
	b.WriteString("\n== all goroutines ==\n")
	b.Write(allStacks())

	report := b.String()
	path, err := p.saveReport(base, report)
	io.WriteString(p.cfg.Stderr, p.redact(report))
	if err != nil {
		fmt.Fprintf(p.cfg.Stderr, "\ndiag: crash report not written: %v\n", err)
	} else {
		fmt.Fprintf(p.cfg.Stderr, "\ndiag: crash report: %s\n", path)
	}
	if p.fatal != nil {
		// The runtime appends its own output to this file when the panic
		// ends the process.
		fmt.Fprintf(p.fatal, "\nA crash report was written to %s\n", p.redact(path))
	}
}

// ReportError writes a crash report for an error that ends the process
// without a panic, such as a lost GPU device (decision 0020: fatal, then
// relaunch). kind names the report file ("device-lost-...txt"). The report
// has the error and what it wraps, the frame, the build, the system, the
// renderer's caps, the last frames, every goroutine's stack and the
// flight-recorder trace, as a crash report does. It is written to a file
// in the report directory, and its path to [Config.Stderr].
func (p *Plugin) ReportError(kind string, err error) (string, error) {
	at := time.Now()
	frame := p.hb.frame.Load()
	base := reportBase(kind, at, frame)
	tracePath, _ := p.writeFlightTrace(base)

	var b strings.Builder
	fmt.Fprintf(&b, "trogon %s report\n\nerror: %v\n", kind, err)
	writeWrapped(&b, err)
	fmt.Fprintf(&b, "frame %d\n", frame)
	p.writeContext(&b, at, tracePath)
	b.WriteString("\n== all goroutines ==\n")
	b.Write(allStacks())

	path, werr := p.saveReport(base, b.String())
	if werr != nil {
		fmt.Fprintf(p.cfg.Stderr, "diag: %s report not written: %v\n", kind, werr)
		return "", werr
	}
	fmt.Fprintf(p.cfg.Stderr, "diag: %s report: %s\n", kind, path)
	return path, nil
}

// writeWrapped writes the errors err wraps, one per line and indented by
// depth, following both single wrapping and errors.Join or a %w used twice.
func writeWrapped(b *strings.Builder, err error) {
	var walk func(e error, depth int)
	walk = func(e error, depth int) {
		var inner []error
		switch u := e.(type) {
		case interface{ Unwrap() error }:
			if w := u.Unwrap(); w != nil {
				inner = []error{w}
			}
		case interface{ Unwrap() []error }:
			inner = u.Unwrap()
		}
		for _, w := range inner {
			if w == nil {
				continue
			}
			fmt.Fprintf(b, "%s wraps: %v [%T]\n", strings.Repeat("  ", depth), w, w)
			walk(w, depth+1)
		}
	}
	walk(err, 1)
}

// stageName names where the frame is, from the heartbeat.
func (p *Plugin) stageName() string {
	s := p.hb.stage.Load()
	if s < 0 {
		return "no frame half (between halves)"
	}
	return core.Stage(s).String()
}

// writeContext writes the sections every report shares: time, state,
// build, system, renderer caps, the trace file and the last frames.
func (p *Plugin) writeContext(b *strings.Builder, at time.Time, tracePath string) {
	fmt.Fprintf(b, "time %s\napp state %s\n", at.Format(time.RFC3339Nano), core.AppState(p.hb.state.Load()))
	fmt.Fprintf(b, "\n== build ==\n%s\n", buildSummary())
	if bi, ok := debug.ReadBuildInfo(); ok {
		b.WriteString(bi.String())
	}
	fmt.Fprintf(b, "\n== system ==\n%s/%s, %d CPUs, GOMAXPROCS %d, pid %d\n",
		runtime.GOOS, runtime.GOARCH, runtime.NumCPU(), runtime.GOMAXPROCS(0), os.Getpid())
	b.WriteString("\n== renderer caps ==\n")
	if p.caps == "" {
		b.WriteString("no renderer\n")
	} else {
		b.WriteString(p.caps + "\n")
	}
	if tracePath != "" {
		fmt.Fprintf(b, "\n== trace ==\n%s (go tool trace)\n", tracePath)
	}
	b.WriteString("\n== last frames (oldest first; durations in microseconds) ==\n")
	// The frame goroutine holds mu only to copy one frame. If this runs on
	// that goroutine while it holds mu (a panic inside commit), skip.
	if !p.mu.TryLock() {
		b.WriteString("(frame ring busy)\n")
		return
	}
	frames := make([]perf.FrameStats, p.count)
	p.copyRingLocked(frames)
	p.mu.Unlock()
	writeFrameTable(b, frames)
}

// writeFrameTable writes frames as a fixed-width table.
func writeFrameTable(b *strings.Builder, frames []perf.FrameStats) {
	if len(frames) == 0 {
		b.WriteString("(none recorded)\n")
		return
	}
	us := func(d time.Duration) int64 { return d.Microseconds() }
	fmt.Fprintf(b, "%8s %9s %9s %9s %5s %8s %5s %6s %s\n",
		"frame", "period", "update", "draw", "ticks", "allocs", "gc", "draws", "flags")
	for _, f := range frames {
		flags := ""
		if f.Hitch {
			flags += " hitch"
		}
		if f.Settling {
			flags += " settling"
		}
		if f.State != core.AppActive {
			flags += " " + f.State.String()
		}
		fmt.Fprintf(b, "%8d %9d %9d %9d %5d %8d %5d %6d%s\n",
			f.Frame, us(f.Period), us(f.Update), us(f.Draw), f.Ticks, f.Allocs, f.GCPauses, f.Draws, flags)
	}
}

// buildSummary is one line naming the program and the toolchain.
func buildSummary() string {
	s := fmt.Sprintf("%s %s/%s", runtime.Version(), runtime.GOOS, runtime.GOARCH)
	if bi, ok := debug.ReadBuildInfo(); ok {
		s = fmt.Sprintf("%s %s, %s", bi.Path, bi.Main.Version, s)
		for _, kv := range bi.Settings {
			if kv.Key == "vcs.revision" || kv.Key == "vcs.modified" {
				s += ", " + kv.Key + "=" + kv.Value
			}
		}
	}
	return s
}

// allStacks returns every goroutine's stack.
func allStacks() []byte {
	buf := make([]byte, 1<<16)
	for {
		n := runtime.Stack(buf, true)
		if n < len(buf) {
			return buf[:n]
		}
		if len(buf) >= 64<<20 {
			return append(buf[:n], "\n... truncated\n"...)
		}
		buf = make([]byte, 2*len(buf))
	}
}

// saveReport writes the text report named base into the report
// directory, or with the rest of its crash bundle when bundles are on.
func (p *Plugin) saveReport(base, text string) (string, error) {
	path := p.reportFile(base, ".txt", BundleReport)
	if err := writeFile(path, []byte(p.redact(text))); err != nil {
		return path, err
	}
	if p.bundled(base) {
		p.writeBundle(base)
		return filepath.Dir(path), nil
	}
	return path, nil
}

// openFatalOutput opens the fatal crash output file, writes its header and
// hands it to the runtime.
func (p *Plugin) openFatalOutput() error {
	if err := os.MkdirAll(p.cfg.Dir, 0o755); err != nil {
		return fmt.Errorf("diag: fatal output: %w", err)
	}
	base := reportBase("fatal", time.Now(), 0)
	path := p.reportFile(base, ".txt", BundleFatalOutput)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("diag: fatal output: %w", err)
	}
	if p.bundled(base) {
		if err := writeFile(filepath.Join(filepath.Dir(path), bundleMarker), nil); err != nil {
			return err
		}
		_ = writeFile(filepath.Join(filepath.Dir(path), BundleBuild), []byte(p.redact(p.buildInfo())))
	}
	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("diag: fatal output: %w", err)
	}
	io.WriteString(f, p.redact(fmt.Sprintf("trogon fatal error output\n\nThe runtime writes here if the process dies of a fatal error or an unrecovered panic.\n\n== build ==\n%s\n== system ==\n%s/%s, %d CPUs, pid %d\n== renderer caps ==\n%s\n\n== runtime output ==\n",
		buildSummary(), runtime.GOOS, runtime.GOARCH, runtime.NumCPU(), os.Getpid(), p.caps)))
	if err := debug.SetCrashOutput(f, debug.CrashOptions{}); err != nil {
		f.Close()
		os.Remove(path)
		return fmt.Errorf("diag: fatal output: %w", err)
	}
	debug.SetTraceback("all")
	p.fatal, p.fatalPath = f, path
	return nil
}

// closeFatalOutput takes the file back from the runtime and removes it: the
// run ended cleanly.
func (p *Plugin) closeFatalOutput() {
	if p.fatal == nil {
		return
	}
	_ = debug.SetCrashOutput(nil, debug.CrashOptions{})
	p.fatal.Close()
	os.Remove(p.fatalPath)
	if dir := filepath.Dir(p.fatalPath); p.bundled(filepath.Base(dir)) {
		os.RemoveAll(dir)
	}
	p.fatal, p.fatalPath = nil, ""
}

// FatalOutputPath returns the path of the fatal crash output file, or ""
// when [Config.FatalOutput] is off or the plugin is not initialized.
func (p *Plugin) FatalOutputPath() string { return p.fatalPath }
