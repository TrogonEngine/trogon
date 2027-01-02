package plugin_test

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/content/plugin"
	"github.com/trogonengine/trogon/foundation/core"
)

// A standalone main package keeps the compiler test independent of a module
// proxy and uses a real TGP1 peer instead of substituting the build command.
const livePeer = `package main
import ("encoding/binary";"io";"os")
func main(){
 START
 var state []byte
 for {
  var header [16]byte
  if _,err:=io.ReadFull(os.Stdin,header[:]);err!=nil{return}
  order:=binary.LittleEndian
  op:=order.Uint32(header[8:])
  data:=make([]byte,order.Uint32(header[12:]))
  if _,err:=io.ReadFull(os.Stdin,data);err!=nil{return}
  switch op{
  case 2: state=data; RESTORE; data=state
  case 3: data=order.AppendUint64(state,uint64(os.Getpid()))
  case 4: os.Exit(17)
  }
  order.PutUint32(header[8:],0)
  order.PutUint32(header[12:],uint32(len(data)))
  os.Stdout.Write(header[:]);os.Stdout.Write(data)
  if op==1{return}
 }
}`

func TestLiveReload(t *testing.T) {
	t.Setenv("GOWORK", "off")
	t.Setenv("GOPROXY", "off")
	dir := t.TempDir()
	builds := t.TempDir()
	t.Setenv("TMPDIR", builds)
	t.Setenv("TMP", builds)
	t.Setenv("TEMP", builds)
	write := func(file, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, file), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module live.test/worker\n\ngo 1.23\n")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cfg := plugin.Config{ID: "test.live", Path: exe, Args: []string{"-test.run=^TestPeer$"}, Env: []string{"TROGON_TEST_PEER=echo", "GORACE=atexit_sleep_ms=0"}, Optional: true}
	if runtime.GOOS == "linux" {
		cfg.MaxResidentBytes = 192 << 20
	}
	live, err := plugin.NewLive(cfg, dir, 2)
	if err != nil {
		t.Fatal(err)
	}
	app := core.NewApp(live)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.Shutdown(); err != nil {
			t.Error(err)
		}
	})
	ctx := context.Background()
	state := []byte("position")
	check := func() {
		t.Helper()
		got, err := live.Call(ctx, 3, state)
		if err != nil || string(got) != string(state) {
			t.Fatalf("lost original: %q %v", got, err)
		}
	}
	wait := func(ready bool) {
		t.Helper()
		deadline := time.Now().Add(30 * time.Second)
		for {
			s := live.Status()
			if s.Ready == ready && (ready || s.Problem != "") {
				t.Logf("%+v", s)
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("waiting for ready=%t: %+v", ready, s)
			}
			check()
			time.Sleep(10 * time.Millisecond)
		}
	}
	code := func(start, restore string) string {
		return strings.NewReplacer("START", start, "RESTORE", restore).Replace(livePeer)
	}
	write("main.go", "package main\ninvalid")
	wait(false)
	check()
	write("main.go", code("os.Exit(5)", ""))
	for deadline := time.Now().Add(30 * time.Second); strings.Contains(live.Status().Problem, "plugin build"); {
		if time.Now().After(deadline) {
			t.Fatal(live.Status())
		}
		time.Sleep(time.Millisecond * 10)
	}
	wait(false)
	if strings.Contains(live.Status().Problem, "plugin build") {
		t.Fatal(live.Status())
	}
	write("main.go", code("", ""))
	wait(true)
	func() {
		defer func() {
			if recover() != "invalid replacement" {
				t.Fatal("expected validator panic")
			}
		}()
		_, _ = live.ApplyChecked(ctx, state, func([]byte) error { panic("invalid replacement") })
	}()
	check()
	for _, failure := range []string{"state=nil", "os.Exit(12)"} {
		write("main.go", code("", failure))
		wait(true)
		if ok, err := live.Apply(ctx, state); ok || err == nil {
			t.Fatal(ok, err)
		}
		check()
	}
	if err := live.SetLimits(4, 2); err == nil {
		t.Fatal("accepted inverted limits")
	}
	if runtime.GOOS == "linux" {
		// A candidate with an impossibly small budget must fail even though
		// the initial service is optional. Later saves use the original limits.
		if err := live.SetLimits(1, 0); err != nil {
			t.Fatal(err)
		}
		for deadline := time.Now().Add(30 * time.Second); ; {
			s := live.Status()
			if strings.Contains(s.Problem, "resident memory budget exceeded") {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal(s)
			}
			check()
			time.Sleep(10 * time.Millisecond)
		}
		if live.Status().MaxResidentBytes != cfg.MaxResidentBytes {
			t.Fatal(live.Status())
		}
	}
	write("main.go", code("", ""))
	wait(true)
	bad := errors.New("unusable output")
	if ok, err := live.ApplyChecked(ctx, state, func([]byte) error { return bad }); ok || !errors.Is(err, bad) || live.Status().Generation != 0 {
		t.Fatal("invalid candidate", ok, err, live.Status())
	}
	check()
	live.Rebuild()
	wait(true)
	if runtime.GOOS == "linux" {
		if err := live.SetLimits(64<<20, 0); err != nil {
			t.Fatal(err)
		}
		if live.Status().MaxResidentBytes != cfg.MaxResidentBytes {
			t.Fatal("premature limit change")
		}
	} else {
		live.Rebuild()
	}
	if ok, err := live.Apply(ctx, state); ok || err != nil {
		t.Fatal("stale candidate", ok, err)
	}
	wait(true)
	if ok, err := live.Apply(ctx, state); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if s := live.Status(); s.Generation != 1 || s.Ready || s.Problem != "" {
		t.Fatal(s)
	}
	got, err := live.Call(ctx, 3, nil)
	if err != nil || len(got) != len(state)+8 || string(got[:len(state)]) != string(state) {
		t.Fatalf("restore %q %v", got, err)
	}
	pid := binary.LittleEndian.Uint64(got[len(state):])
	if pid == 0 {
		t.Fatal("no pid")
	}
	if cfg.MaxResidentBytes != 0 {
		if live.Status().MaxResidentBytes != 64<<20 {
			t.Fatal("limit not applied")
		}
		if mem, ok := live.Memory(); !ok || mem.ResidentBytes == 0 {
			t.Fatal("missing memory monitor", mem)
		}
	}
	if _, err := live.Call(ctx, 4, nil); err == nil {
		t.Fatal("expected crash")
	}
	if err := live.Restart(); err != nil {
		t.Fatal(err)
	}
	got, err = live.Call(ctx, 3, nil)
	if err != nil || len(got) != 8 || binary.LittleEndian.Uint64(got) == pid {
		t.Fatal("restart lost new executable", got, err)
	}
	// Stop with another valid candidate waiting at the frame boundary.
	live.Rebuild()
	for deadline := time.Now().Add(30 * time.Second); !live.Status().Ready; {
		if time.Now().After(deadline) {
			t.Fatal(live.Status())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := app.Shutdown(); err != nil {
		t.Fatal(err)
	}
	if left, err := os.ReadDir(builds); err != nil || len(left) != 0 {
		t.Fatal("leaked live builds", left, err)
	}
	if _, err := live.Call(ctx, 3, nil); !errors.Is(err, plugin.ErrClosed) {
		t.Fatal(err)
	}
}

// Builds that a newer save or the end of the app stops leave nothing behind.
func TestLiveStoppedBuilds(t *testing.T) {
	t.Setenv("GOWORK", "off")
	t.Setenv("GOPROXY", "off")
	dir, builds := t.TempDir(), t.TempDir()
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, builds)
	}
	for file, data := range map[string]string{
		"go.mod": "module live.test/worker\n\ngo 1.23\n", "main.go": strings.NewReplacer("START", "", "RESTORE", "").Replace(livePeer),
	} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	live, err := plugin.NewLive(plugin.Config{ID: "test.stopped", Path: exe, Args: []string{"-test.run=^TestPeer$"},
		Env: []string{"TROGON_TEST_PEER=echo", "GORACE=atexit_sleep_ms=0"}}, dir, 2)
	if err != nil {
		t.Fatal(err)
	}
	app := core.NewApp(live)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for range 4 { // each stops the one before, and Shutdown the last
		live.Rebuild()
		for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(time.Millisecond) {
			found := false
			for _, pattern := range []string{"go-build*", "trogon-plugin-*/go-build*"} {
				work, _ := filepath.Glob(filepath.Join(builds, pattern))
				for _, w := range work {
					found = found || !seen[w]
					seen[w] = true
				}
			}
			if found {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("no build started: %+v", live.Status())
			}
		}
	}
	if err := app.Shutdown(); err != nil {
		t.Fatal(err)
	}
	if left, err := os.ReadDir(builds); err != nil || len(left) != 0 {
		t.Fatal("left behind:", left, err)
	}
}

// A limit change that SetLimits accepted survives failures the limits did not
// cause: a source that does not compile, a worker that rejects the request and
// a validator that refuses a reply.
// The next good build runs with it.
func TestLiveLimitsSurviveUnrelatedFailures(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("resident limits are enforced on Linux")
	}
	t.Setenv("GOWORK", "off")
	t.Setenv("GOPROXY", "off")
	dir := t.TempDir()
	builds := t.TempDir()
	t.Setenv("TMPDIR", builds)
	write := func(file, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, file), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module live.test/worker\n\ngo 1.23\n")
	write("main.go", strings.NewReplacer("START", "", "RESTORE", "").Replace(livePeer))
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cfg := plugin.Config{ID: "test.limits", Path: exe, Args: []string{"-test.run=^TestPeer$"}, Env: []string{"TROGON_TEST_PEER=echo", "GORACE=atexit_sleep_ms=0"}, Optional: true, MaxResidentBytes: 192 << 20}
	live, err := plugin.NewLive(cfg, dir, 2)
	if err != nil {
		t.Fatal(err)
	}
	app := core.NewApp(live)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.Shutdown(); err != nil {
			t.Error(err)
		}
	})
	ctx := context.Background()
	state := []byte("position")
	// settle waits for the build started after since to finish.
	settle := func(since time.Duration) plugin.LiveStatus {
		t.Helper()
		for deadline := time.Now().Add(60 * time.Second); ; {
			s := live.Status()
			if !s.Building && s.Build != since && (s.Ready || s.Problem != "") {
				return s
			}
			if time.Now().After(deadline) {
				t.Fatalf("no build finished: %+v", s)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	apply := func(want uint64) {
		t.Helper()
		if ok, err := live.Apply(ctx, state); !ok || err != nil {
			t.Fatal(ok, err, live.Status())
		}
		if got := live.Status().MaxResidentBytes; got != want {
			t.Fatalf("resident limit %d, want %d", got, want)
		}
	}
	live.Rebuild()
	settle(-1)
	apply(192 << 20)

	// The source stops compiling, then the limit changes, then it is fixed.
	before := live.Status().Build
	write("main.go", "package main\ninvalid")
	if s := settle(before); !strings.Contains(s.Problem, "plugin build") {
		t.Fatal(s)
	}
	before = live.Status().Build
	if err := live.SetLimits(256<<20, 0); err != nil {
		t.Fatal(err)
	}
	if s := settle(before); !strings.Contains(s.Problem, "plugin build") {
		t.Fatal(s)
	}
	before = live.Status().Build
	write("main.go", strings.NewReplacer("START", "", "RESTORE", "").Replace(livePeer))
	if s := settle(before); !s.Ready {
		t.Fatal(s)
	}
	apply(256 << 20)

	// The validator refuses the candidate built with a new limit.
	before = live.Status().Build
	if err := live.SetLimits(128<<20, 0); err != nil {
		t.Fatal(err)
	}
	if s := settle(before); !s.Ready {
		t.Fatal(s)
	}
	bad := errors.New("unusable output")
	if ok, err := live.ApplyChecked(ctx, state, func([]byte) error { return bad }); ok || !errors.Is(err, bad) {
		t.Fatal(ok, err)
	}
	before = live.Status().Build
	live.Rebuild()
	if s := settle(before); !s.Ready {
		t.Fatal(s)
	}
	apply(128 << 20)

	// The worker answers the probe with an error.
	before = live.Status().Build
	good := strings.NewReplacer("START", "", "RESTORE", "").Replace(livePeer)
	write("main.go", strings.Replace(good, "order.PutUint32(header[8:],0)", "order.PutUint32(header[8:],0);if op==2{order.PutUint32(header[8:],1)}", 1))
	if s := settle(before); !s.Ready {
		t.Fatal(s)
	}
	before = live.Status().Build
	if err := live.SetLimits(160<<20, 0); err != nil {
		t.Fatal(err)
	}
	if s := settle(before); !s.Ready {
		t.Fatal(s)
	}
	if ok, err := live.Apply(ctx, state); ok || !errors.As(err, new(*plugin.RemoteError)) {
		t.Fatal(ok, err)
	}
	before = live.Status().Build
	write("main.go", good)
	if s := settle(before); !s.Ready {
		t.Fatal(s)
	}
	apply(160 << 20)
}
