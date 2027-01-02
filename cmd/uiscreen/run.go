package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/hot"
)

const (
	saveEvery = 2 * time.Second // how much is lost after a crash
	saveTime  = time.Second     // how long a program may take to save
	readyTime = 2 * time.Minute // how long it may take until it draws, such as to replay a long game
	stopTime  = 2 * time.Second // how long it may take to end
)

// runner builds a program when its files change, and lets the new one take
// over from the old one. All but the goroutines that it starts is in run.
type runner struct {
	pkg   string
	args  []string
	every time.Duration // between two looks at the files
	out   io.Writer

	temp    string
	builds  int
	build   *build   // the one that goes on
	now     *process // the one that the user sees
	next    *process // the one that will take over
	state   json.RawMessage
	waiting bool // next waits for the state of now
	events  chan func()
	ended   error // why run returns, if over
	over    bool
}

// build is a run of "go build".
type build struct {
	stop    context.CancelFunc
	program string
	began   time.Time
	done    chan struct{}
}

// process is a program that runs.
type process struct {
	cmd   *exec.Cmd
	file  string
	began time.Time // the build
	done  chan struct{}
	err   error // after done

	conn   net.Conn // nil for a program without package hot
	serves bool
	alone  bool
	ready  bool
	saved  chan json.RawMessage // what it has written, for runner.save
}

// runProgram is "uiscreen run".
func runProgram(pkg string, args []string, out io.Writer) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := isProgram(ctx, pkg); err != nil {
		return err
	}
	return (&runner{pkg: pkg, args: args, every: 200 * time.Millisecond, out: out}).run(ctx)
}

// isProgram returns an error if a package is not one program.
func isProgram(ctx context.Context, pkg string) error {
	cmd := exec.CommandContext(ctx, "go", "list", "-buildvcs=false", "-f", "{{.Name}}", pkg) //nolint:gosec // the user names the package
	cmd.Stderr = os.Stderr
	text, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("%s: %w", pkg, err)
	}
	if strings.TrimSpace(string(text)) != "main" {
		return fmt.Errorf("%s is not one program", pkg)
	}
	return nil
}

func (r *runner) sayf(format string, args ...any) {
	_, _ = fmt.Fprintf(r.out, "uiscreen: "+format+"\n", args...)
}

func (r *runner) end(err error) { r.ended, r.over = err, true }

// post runs f in run.
func (r *runner) post(ctx context.Context, f func()) {
	select {
	case r.events <- f:
	case <-ctx.Done():
	}
}

func (r *runner) run(ctx context.Context) (err error) {
	if r.temp, err = os.MkdirTemp("", "uiscreen-"); err != nil {
		return err
	}
	r.events = make(chan func(), 64)
	ctx, cancel := context.WithCancel(ctx)
	defer func() {
		r.stop(r.next)
		r.stop(r.now)
		cancel()
		if r.build != nil {
			<-r.build.done
		}
		err = errors.Join(err, os.RemoveAll(r.temp))
	}()
	files, err := sources(ctx, r.pkg)
	if err != nil {
		return err
	}
	seen := files.stamp()
	r.start(ctx)
	tick, save := time.NewTicker(r.every), time.NewTicker(saveEvery)
	defer tick.Stop()
	defer save.Stop()
	waiting := ""
	for !r.over {
		select {
		case <-ctx.Done():
			return nil
		case f := <-r.events:
			f()
		case <-save.C:
			if r.now != nil && r.now.ready && r.now.serves {
				r.now.write(hot.Message{Do: hot.Save})
			}
		case <-tick.C:
			now := files.stamp()
			if now == seen {
				waiting = ""
				continue
			}
			if now != waiting { // until an editor has written all of them
				waiting = now
				continue
			}
			if f, err := sources(ctx, r.pkg); err == nil { // it can use others now
				files.add(f)
				now = files.stamp()
			}
			seen, waiting = now, ""
			r.start(ctx)
		}
	}
	return r.ended
}

// start builds the program, in place of a build that goes on.
func (r *runner) start(ctx context.Context) {
	if r.build != nil {
		r.build.stop()
	}
	r.builds++
	program := filepath.Join(r.temp, fmt.Sprintf("program%d", r.builds))
	if runtime.GOOS == "windows" {
		program += ".exe"
	}
	ctx2, stop := context.WithCancel(ctx)
	b := &build{stop: stop, program: program, began: time.Now(), done: make(chan struct{})}
	r.build = b
	go func() {
		defer stop()
		defer close(b.done)
		// Without the tables for a debugger, linking takes half the time. The
		// lines in a panic stay.
		cmd := exec.CommandContext(ctx2, "go", "build", "-buildvcs=false", "-ldflags=-s -w", "-o", program, r.pkg) //nolint:gosec // the user names the package
		text, err := cmd.CombinedOutput()
		go r.post(ctx, func() { r.built(ctx, b, text, err) })
	}()
}

// built starts the new program, next to the old one if both can do that.
func (r *runner) built(ctx context.Context, b *build, text []byte, err error) {
	if r.build != b { // there is a newer one
		_ = os.Remove(b.program)
		return
	}
	r.build = nil
	_, _ = r.out.Write(text)
	switch {
	case err != nil && r.now != nil:
		r.sayf("it does not build. The old program goes on.")
		return
	case err != nil:
		r.sayf("it does not build. Save a file to try again.")
		return
	}
	r.drop()
	if r.now != nil && same(r.now.file, b.program) {
		r.sayf("the program is the same as before.")
		_ = os.Remove(b.program)
		return
	}
	if r.now != nil && r.now.ready && r.now.serves && !r.now.alone {
		if r.next, err = r.launch(ctx, b); err != nil {
			r.sayf("it does not start: %v", err)
		}
		return
	}
	if r.now != nil && r.now.serves {
		r.save(r.now)
	}
	r.stop(r.now)
	if r.now, err = r.launch(ctx, b); err != nil {
		r.end(err)
		return
	}
	r.sayf("started after %v", since(b.began))
}

// drop stops the program that would have taken over.
func (r *runner) drop() {
	r.stop(r.next)
	r.next, r.waiting = nil, false
}

// launch starts a program with a socket of its own.
func (r *runner) launch(ctx context.Context, b *build) (*process, error) {
	socket := filepath.Join(r.temp, fmt.Sprintf("s%d", r.builds))
	listener, err := (&net.ListenConfig{}).Listen(ctx, "unix", socket)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(b.program, r.args...) //nolint:gosec,noctx // the user names it, and stop ends it
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, r.out, r.out
	cmd.Env = append(os.Environ(), hot.Env+"="+socket)
	if err := cmd.Start(); err != nil {
		_ = listener.Close()
		return nil, err
	}
	p := &process{cmd: cmd, file: b.program, began: b.began, done: make(chan struct{}), saved: make(chan json.RawMessage, 1)}
	go func() {
		p.err = cmd.Wait()
		close(p.done)
		_ = listener.Close()
		r.post(ctx, func() { r.exited(p) })
	}()
	go func() {
		conn, err := listener.Accept()
		_ = listener.Close()
		if err != nil {
			return // it has ended without
		}
		r.post(ctx, func() { p.conn = conn })
		in := json.NewDecoder(bufio.NewReader(conn))
		for {
			var m hot.Message
			if err := in.Decode(&m); err != nil {
				_ = conn.Close()
				return
			}
			if m.Do == hot.State {
				select {
				case p.saved <- m.State:
				default:
				}
			}
			r.post(ctx, func() { r.got(ctx, p, &m) })
		}
	}()
	time.AfterFunc(readyTime, func() { r.post(ctx, func() { r.late(p) }) })
	return p, nil
}

func since(t time.Time) time.Duration { return time.Since(t).Round(time.Millisecond) }

// got does what a program asks for.
func (r *runner) got(ctx context.Context, p *process, m *hot.Message) {
	if p != r.now && p != r.next {
		return
	}
	switch m.Do {
	case hot.Serve:
		p.serves, p.alone = true, m.Alone
	case hot.State:
		if p == r.now && len(m.State) > 0 {
			r.state = m.State
		}
		r.give()
	case hot.Load:
		if p == r.now || r.now == nil || !r.now.serves {
			p.write(hot.Message{Do: hot.State, State: r.state})
			return
		}
		r.waiting = true
		r.now.write(hot.Message{Do: hot.Save})
		time.AfterFunc(saveTime, func() {
			r.post(ctx, func() { // it may not draw now
				if p == r.next {
					r.give()
				}
			})
		})
	case hot.Ready:
		p.ready = true
		if p != r.next {
			return
		}
		old := r.now
		r.now, r.next, r.waiting = p, nil, false
		r.stop(old)
		r.sayf("the new program goes on after %v", since(p.began))
	}
}

// give sends the state to the program that has asked for it.
func (r *runner) give() {
	if r.waiting && r.next != nil {
		r.next.write(hot.Message{Do: hot.State, State: r.state})
	}
	r.waiting = false
}

// save waits for the state of a program that will end.
func (r *runner) save(p *process) {
	select {
	case <-p.saved: // an older one
	default:
	}
	p.write(hot.Message{Do: hot.Save})
	select {
	case state := <-p.saved:
		if len(state) > 0 {
			r.state = state
		}
	case <-p.done:
	case <-time.After(saveTime):
	}
}

// exited is after the end of a program that nobody has stopped.
func (r *runner) exited(p *process) {
	switch p {
	case r.next:
		r.drop()
		r.sayf("the new program ended before it has drawn: %v. The old one goes on.", reason(p.err))
	case r.now:
		if p.err == nil { // the user has closed it
			r.end(nil)
			return
		}
		r.remove(p)
		r.now = nil
		r.sayf("the program ended: %v. Save a file to start it again.", p.err)
		if r.next != nil {
			r.now, r.next = r.next, nil
			r.give()
		}
	}
}

func reason(err error) any {
	if err == nil {
		return "without an error"
	}
	return err
}

// late is for a program that has not drawn in time.
func (r *runner) late(p *process) {
	if p == r.next {
		r.drop()
		r.sayf("the new program has not drawn in %v. The old one goes on.", readyTime)
	}
}

// stop ends a program. Without package hot it can save something where the
// system lets a program ask for the end of another one.
func (r *runner) stop(p *process) {
	if p == nil {
		return
	}
	defer r.remove(p)
	if p.conn != nil && p.ready && p.serves {
		p.write(hot.Message{Do: hot.Quit})
	} else if p.cmd.Process.Signal(os.Interrupt) != nil {
		_ = p.cmd.Process.Kill()
	}
	end := time.After(stopTime)
	select {
	case <-p.done:
	case <-end:
		_ = p.cmd.Process.Kill()
		<-p.done
	}
}

func (r *runner) remove(p *process) {
	if p.conn != nil {
		_ = p.conn.Close()
	}
	_ = os.Remove(p.file)
}

func (p *process) write(m hot.Message) {
	if p.conn != nil {
		_ = p.conn.SetWriteDeadline(time.Now().Add(time.Second))
		_ = json.NewEncoder(p.conn).Encode(m)
	}
}

// same reports whether two files are equal.
func same(a, b string) bool {
	x, err := os.ReadFile(a) //nolint:gosec // from go build
	if err != nil {
		return false
	}
	y, err := os.ReadFile(b) //nolint:gosec // from go build
	return err == nil && bytes.Equal(x, y)
}

// watched are the files that a program is built from, without those that do
// not change.
type watched struct{ files, dirs []string }

// sources finds the files of a program: those of its module and of others
// that are folders of the user, as go.work and replace name them. Files in the
// program, such as shaders, are among them. Screens and styles are not, as a
// program reads those again itself.
func sources(ctx context.Context, pkg string) (*watched, error) {
	cmd := exec.CommandContext(ctx, "go", "list", "-e", "-deps", "-buildvcs=false", //nolint:gosec // the user names the package
		"-json=Dir,Standard,GoFiles,CgoFiles,CFiles,HFiles,SFiles,SysoFiles,EmbedFiles,InvalidGoFiles,Module", pkg)
	text, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list %s: %w", pkg, err)
	}
	w := &watched{}
	for in := json.NewDecoder(bytes.NewReader(text)); ; {
		var p struct {
			Dir                                                                              string
			Standard                                                                         bool
			GoFiles, CgoFiles, CFiles, HFiles, SFiles, SysoFiles, EmbedFiles, InvalidGoFiles []string
			Module                                                                           *struct {
				Main    bool
				GoMod   string
				Replace *struct{ Version string }
			}
		}
		if err := in.Decode(&p); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, err
		}
		m := p.Module
		if p.Standard || m == nil || !m.Main && (m.Replace == nil || m.Replace.Version != "") {
			continue
		}
		w.dirs = append(w.dirs, p.Dir)
		for _, name := range slices.Concat(p.GoFiles, p.CgoFiles, p.CFiles, p.HFiles, p.SFiles, p.SysoFiles, p.EmbedFiles, p.InvalidGoFiles) {
			if ext := filepath.Ext(name); ext != ".screen" && ext != ".style" {
				w.files = append(w.files, filepath.Join(p.Dir, name))
			}
		}
		if !slices.Contains(w.files, m.GoMod) {
			w.files = append(w.files, m.GoMod)
		}
	}
	if work, err := exec.CommandContext(ctx, "go", "env", "GOWORK").Output(); err == nil {
		if name := strings.TrimSpace(string(work)); name != "" && name != "off" {
			w.files = append(w.files, name)
		}
	}
	return w, nil
}

// add takes also what another look has found. Those of before stay, as a
// mistake in one file can hide others.
func (w *watched) add(o *watched) {
	w.files, w.dirs = append(w.files, o.files...), append(w.dirs, o.dirs...)
	slices.Sort(w.files)
	slices.Sort(w.dirs)
	w.files, w.dirs = slices.Compact(w.files), slices.Compact(w.dirs)
}

// stamp describes the files. It is different after one has changed, and after
// a folder has got another Go file.
func (w *watched) stamp() string {
	var b strings.Builder
	for _, name := range w.files {
		if info, err := os.Stat(name); err == nil { // an editor may be replacing it
			_, _ = fmt.Fprintln(&b, name, info.Size(), info.ModTime().UnixNano())
		}
	}
	for _, dir := range w.dirs {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if name := e.Name(); filepath.Ext(name) == ".go" && !strings.HasSuffix(name, "_test.go") && !strings.HasPrefix(name, ".") {
				_, _ = fmt.Fprintln(&b, name)
			}
		}
	}
	return b.String()
}
