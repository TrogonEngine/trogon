package plugin_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/trogonengine/trogon"
	"github.com/trogonengine/trogon/content/plugin"
	"github.com/trogonengine/trogon/foundation/core"
)

// TestPeer runs as a separate executable to exercise real pipes and exit
// handling even when the C++ and Rust compilers are unavailable.
func TestPeer(t *testing.T) {
	mode := os.Getenv("TROGON_TEST_PEER")
	if mode == "" {
		return
	}
	if os.Getenv("TROGON_TEST_SECRET") != "" {
		os.Exit(20)
	}
	order := binary.LittleEndian
	for seq := uint32(1); ; seq++ {
		if mode == "no-read" && seq > 1 {
			time.Sleep(time.Minute)
		}
		var header [16]byte
		if _, err := io.ReadFull(os.Stdin, header[:]); err != nil {
			os.Exit(21)
		}
		op, n := order.Uint32(header[8:]), order.Uint32(header[12:])
		if string(header[:4]) != "TGP1" || order.Uint32(header[4:]) != seq || (seq == 1) != (op == 0) || n > plugin.MaxPayload {
			os.Exit(22)
		}
		data := make([]byte, n)
		if _, err := io.ReadFull(os.Stdin, data); err != nil {
			os.Exit(23)
		}
		order.PutUint32(header[8:], 0)
		if mode == "wrong-magic" {
			header[3] = '2'
		}
		if op >= plugin.FirstOperation {
			switch mode {
			case "wrong-seq":
				header[4]++
			case "oversized":
				order.PutUint32(header[12:], plugin.MaxPayload+1)
			case "bad-status":
				order.PutUint32(header[8:], 2)
			case "truncated":
				order.PutUint32(header[12:], 100)
				os.Stdout.Write(header[:])
				os.Exit(24)
			case "crash":
				os.Exit(25)
			case "hang":
				time.Sleep(time.Minute)
			}
		}
		os.Stdout.Write(header[:])
		os.Stdout.Write(data)
		if mode == "idle-exit" {
			os.Exit(26)
		}
		if op == 1 {
			if mode == "ignore-exit" {
				time.Sleep(time.Minute)
			}
			os.Exit(0)
		}
	}
}

func peer(t testing.TB, mode string) (*plugin.Process, *core.App) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	p, err := plugin.New(plugin.Config{ID: "test.peer", Path: exe, Args: []string{"-test.run=^TestPeer$"}, Env: []string{"TROGON_TEST_PEER=" + mode, "GORACE=atexit_sleep_ms=0"}, Timeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	app := core.NewApp(p)
	t.Cleanup(func() {
		if err := app.Shutdown(); err != nil {
			t.Error(err)
		}
	})
	return p, app
}

// A schema digest plus a small fixed-size gameplay state, over real pipes.
func BenchmarkLiveRoundTrip(b *testing.B) {
	benchmarkLiveRoundTrip(b, context.Background())
}

func BenchmarkLiveRoundTripCancellable(b *testing.B) {
	benchmarkLiveRoundTrip(b, b.Context())
}

func benchmarkLiveRoundTrip(b *testing.B, ctx context.Context) {
	p, app := peer(b, "echo")
	if err := app.Start(); err != nil {
		b.Fatal(err)
	}
	payload := bytes.Repeat([]byte{3}, 96)
	b.ReportAllocs()
	for b.Loop() {
		got, err := p.Call(ctx, plugin.FirstOperation, payload)
		if err != nil || !bytes.Equal(got, payload) {
			b.Fatal("bad reply", err)
		}
	}
}

func TestLifecycle(t *testing.T) {
	t.Setenv("TROGON_TEST_SECRET", "must not leak")
	p, app := peer(t, "echo")
	assertClosed(t, p)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	if !app.HasCapability("test.peer") {
		t.Fatal("missing plugin capability")
	}
	for _, bad := range []uint32{0, 1} {
		if _, err := p.Call(t.Context(), bad, nil); err == nil {
			t.Fatal("accepted lifecycle operation")
		}
	}
	if _, err := p.Call(t.Context(), 2, make([]byte, plugin.MaxPayload+1)); err == nil {
		t.Fatal("accepted oversized payload")
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := p.Call(cancelled, 2, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	data := bytes.Repeat([]byte{0, 10, 13, 255}, plugin.MaxPayload/4)
	if got, err := p.Call(t.Context(), 2, data); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("1 MiB round trip failed: %v", err)
	}
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			got, err := p.Call(t.Context(), uint32(2+i), []byte{byte(i)})
			if err != nil || !bytes.Equal(got, []byte{byte(i)}) {
				t.Errorf("call %d: %x, %v", i, got, err)
			}
		})
	}
	wg.Wait()
	if err := app.Shutdown(); err != nil {
		t.Fatal(err)
	}
	assertClosed(t, p)
}

func assertClosed(t *testing.T, p *plugin.Process) {
	t.Helper()
	if _, err := p.Call(t.Context(), 2, nil); !errors.Is(err, plugin.ErrClosed) {
		t.Fatalf("expected closed, got %v", err)
	}
}

func TestRejectIncompatiblePlugin(t *testing.T) {
	if _, err := plugin.New(plugin.Config{ID: "test", Path: "untrusted-path"}); err == nil {
		t.Fatal("accepted relative path")
	}
	p, app := peer(t, "wrong-magic")
	if err := app.Start(); !errors.Is(err, plugin.ErrProtocol) {
		t.Fatalf("handshake: %v", err)
	}
	assertClosed(t, p)
}

func TestBrokenProcess(t *testing.T) {
	for _, mode := range []string{"wrong-seq", "oversized", "bad-status", "truncated", "crash", "hang", "no-read", "ignore-exit"} {
		t.Run(mode, func(t *testing.T) {
			p, app := peer(t, mode)
			if err := app.Start(); err != nil {
				t.Fatal(err)
			}
			if mode == "ignore-exit" {
				if err := app.Shutdown(); !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("shutdown: %v", err)
				}
				assertClosed(t, p)
				return
			}
			ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
			defer cancel()
			_, err := p.Call(ctx, 2, make([]byte, plugin.MaxPayload))
			switch mode {
			case "hang", "no-read":
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("timeout: %v", err)
				}
			case "truncated", "crash":
				if err == nil {
					t.Fatal("expected I/O error")
				}
			default:
				if !errors.Is(err, plugin.ErrProtocol) {
					t.Fatalf("protocol error: %v", err)
				}
			}
			assertClosed(t, p)
		})
	}
}

// A child that ends between calls can be started again right away.
func TestRestartAfterIdleExit(t *testing.T) {
	p, app := peer(t, "idle-exit")
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		err := p.Restart()
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(err)
		}
	}
	if _, err := p.Call(t.Context(), 2, nil); err == nil { // the new one has ended too
		t.Fatal("a child that has ended answered")
	}
	assertClosed(t, p)
}

// A background exchange reuses the deadline timer that guarded hello.
// Once it fires, the next generation must have its own timer and pipes.
func TestRestartAfterBackgroundTimeout(t *testing.T) {
	p, app := peer(t, "hang")
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Call(context.Background(), plugin.FirstOperation, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout: %v", err)
	}
	assertClosed(t, p)
	if err := p.Restart(); err != nil {
		t.Fatal(err)
	}
	if err := app.Shutdown(); err != nil {
		t.Fatal(err)
	}
}

// A host that watches the process ID learns of the end without a call.
func TestIdleExitClearsPID(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	live, err := plugin.NewLive(plugin.Config{ID: "test.pid", Path: exe, Args: []string{"-test.run=^TestPeer$"},
		Env: []string{"TROGON_TEST_PEER=idle-exit", "GORACE=atexit_sleep_ms=0"}}, t.TempDir(), 2)
	if err != nil {
		t.Fatal(err)
	}
	app := core.NewApp(live)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); live.PreviewStatus().PID != 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("still names a process that has ended")
		}
	}
	if err := app.Shutdown(); err != nil {
		t.Fatal(err)
	}
}

// frame encodes one TGP1 request.
func frame(seq, op uint32, payload string) []byte {
	b := binary.LittleEndian.AppendUint32([]byte("TGP1"), seq)
	b = binary.LittleEndian.AppendUint32(b, op)
	return append(binary.LittleEndian.AppendUint32(b, uint32(len(payload))), payload...)
}

func TestServe(t *testing.T) {
	handle := func(op uint32, payload []byte) ([]byte, error) {
		if op != 2 {
			return nil, errors.New("unknown operation")
		}
		return bytes.ToUpper(payload), nil
	}
	in := slices.Concat(frame(1, 0, ""), frame(2, 2, "route"), frame(3, 7, "x"), frame(4, 1, ""), frame(5, 2, "late"))
	var out bytes.Buffer
	if err := plugin.Serve(bytes.NewReader(in), &out, handle); err != nil {
		t.Fatal(err)
	}
	// Replies echo the sequence number and carry a status in place of the operation.
	want := slices.Concat(frame(1, 0, ""), frame(2, 0, "ROUTE"), frame(3, 1, "unknown operation"), frame(4, 0, ""))
	if !bytes.Equal(out.Bytes(), want) {
		t.Fatalf("replies:\n%q\n%q", out.Bytes(), want)
	}
	big := func(uint32, []byte) ([]byte, error) { return make([]byte, plugin.MaxPayload+1), nil }
	if err := plugin.Serve(bytes.NewReader(slices.Concat(frame(1, 0, ""), frame(2, 2, ""))), io.Discard, big); err == nil {
		t.Fatal("sent an oversized reply")
	}
	oversized := binary.LittleEndian.AppendUint32(frame(2, 2, "")[:12], plugin.MaxPayload+1)
	for name, in := range map[string][]byte{
		"wrong magic":       []byte("TGP2\x01\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00"),
		"call before hello": frame(1, 2, ""),
		"second hello":      slices.Concat(frame(1, 0, ""), frame(2, 0, "")),
		"hello with a body": frame(1, 0, "x"),
		"oversized request": slices.Concat(frame(1, 0, ""), oversized),
	} {
		if err := plugin.Serve(bytes.NewReader(in), io.Discard, handle); !errors.Is(err, plugin.ErrRequest) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := plugin.Serve(bytes.NewReader(frame(1, 0, "")), io.Discard, handle); !errors.Is(err, io.EOF) {
		t.Fatalf("host vanished: %v", err)
	}
}

// TestExamplePlugins holds the three example plugins to one contract.
func TestExamplePlugins(t *testing.T) {
	for _, tc := range []struct {
		name, compiler string
		args           []string
	}{
		{"Go", "go", []string{"build", "-o"}},
		{"Rust", "rustc", []string{"--edition=2021", "../../examples/plugin/rust/main.rs", "-o"}},
		{"C++", "c++", []string{"-std=c++17", "../../examples/plugin/cpp/main.cpp", "-o"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			compiler, err := exec.LookPath(tc.compiler)
			if err != nil {
				t.Skipf("%s missing", tc.compiler)
			}
			exe := filepath.Join(t.TempDir(), "flowfield")
			if runtime.GOOS == "windows" {
				exe += ".exe"
			}
			args := append(tc.args, exe)
			if tc.name == "Go" {
				args = append(args, "../../examples/plugin/go")
			}
			if out, err := exec.CommandContext(t.Context(), compiler, args...).CombinedOutput(); err != nil {
				t.Fatalf("compile: %v\n%s", err, out)
			}
			p, err := plugin.New(plugin.Config{ID: "game.crowd", Path: exe})
			if err != nil {
				t.Fatal(err)
			}
			app := trogon.NewSimulation(p)
			if err := app.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := app.Shutdown(); err != nil {
					t.Error(err)
				}
			}()
			words := func(v ...uint32) (b []byte) {
				for _, w := range v {
					b = binary.LittleEndian.AppendUint32(b, w)
				}
				return b
			}
			rejects := func(op uint32, payload []byte, message string) {
				t.Helper()
				var rejection *plugin.RemoteError
				if _, err := p.Call(app.Context(), op, payload); !errors.As(err, &rejection) || rejection.Message != message {
					t.Fatalf("want rejection %q, got %v", message, err)
				}
			}
			rejects(3, words(0, 0), "no level loaded")
			rejects(2, append(words(4, 2), 0, 0, 0), "bad level")
			// A wall splits the level: cells 3 and 7 cannot reach cell 0.
			level := append(words(4, 2), 0, 0, 1, 0, 0, 0, 1, 0)
			if _, err := p.Call(app.Context(), 2, level); err != nil {
				t.Fatal(err)
			}
			rejects(3, words(2, 0), "bad goal")
			rejects(3, words(0, 8), "agent outside level")
			rejects(3, []byte{0, 0, 0}, "bad batch")
			rejects(9, nil, "unknown operation")
			for range 2 {
				got, err := p.Call(app.Context(), 3, words(0, 5, 1, 0, 3, 2, 4))
				if err != nil || !bytes.Equal(got, []byte{2, 2, 0, 255, 255, 4}) {
					t.Fatalf("steps: %v, %v", got, err)
				}
			}
			// The rejected batch built the field and both full batches reused it.
			if got, err := p.Call(app.Context(), 4, nil); err != nil || !bytes.Equal(got, words(1, 2)) {
				t.Fatalf("stats: %v, %v", got, err)
			}
			// A new level invalidates the cached field.
			if _, err := p.Call(app.Context(), 2, append(words(2, 1), 0, 0)); err != nil {
				t.Fatal(err)
			}
			if got, err := p.Call(app.Context(), 3, words(0, 1)); err != nil || !bytes.Equal(got, []byte{2}) {
				t.Fatalf("steps after reload: %v, %v", got, err)
			}
			if got, err := p.Call(app.Context(), 4, nil); err != nil || !bytes.Equal(got, words(2, 2)) {
				t.Fatalf("stats after reload: %v, %v", got, err)
			}
		})
	}
}

// TestSavesPlugin runs the SQLite example when the library is installed.
func TestSavesPlugin(t *testing.T) {
	compiler, err := exec.LookPath("c++")
	if err != nil {
		t.Skip("c++ missing")
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "saves")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	if out, err := exec.CommandContext(t.Context(), compiler, "-std=c++17", "../../examples/plugin/saves/main.cpp", "-lsqlite3", "-o", exe).CombinedOutput(); err != nil {
		if bytes.Contains(out, []byte("sqlite3")) {
			t.Skipf("SQLite development files missing:\n%s", out)
		}
		t.Fatalf("compile: %v\n%s", err, out)
	}
	slot := func(name, data string) []byte {
		return append(binary.LittleEndian.AppendUint32(nil, uint32(len(name))), name+data...)
	}
	// Each session is a new process on the same database file.
	session := func(play func(call func(op uint32, payload []byte) ([]byte, error))) {
		t.Helper()
		p, err := plugin.New(plugin.Config{ID: "game.saves", Path: exe, Args: []string{filepath.Join(dir, "saves.db")}})
		if err != nil {
			t.Fatal(err)
		}
		app := core.NewApp(p)
		if err := app.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := app.Shutdown(); err != nil {
				t.Error(err)
			}
		}()
		play(func(op uint32, payload []byte) ([]byte, error) { return p.Call(app.Context(), op, payload) })
	}
	session(func(call func(uint32, []byte) ([]byte, error)) {
		for _, request := range [][]byte{slot("b", "old"), slot("a", ""), slot("b", "new\x00save")} {
			if _, err := call(2, request); err != nil {
				t.Fatal(err)
			}
		}
		var rejection *plugin.RemoteError
		if _, err := call(2, slot("", "x")); !errors.As(err, &rejection) || rejection.Message != "bad slot name" {
			t.Fatalf("empty name: %v", err)
		}
		if _, err := call(3, []byte("c")); !errors.As(err, &rejection) || rejection.Message != "no such slot" {
			t.Fatalf("missing slot: %v", err)
		}
	})
	session(func(call func(uint32, []byte) ([]byte, error)) {
		if got, err := call(3, []byte("b")); err != nil || string(got) != "new\x00save" {
			t.Fatalf("slot b after restart: %q, %v", got, err)
		}
		if got, err := call(3, []byte("a")); err != nil || len(got) != 0 {
			t.Fatalf("empty save: %q, %v", got, err)
		}
		want := slices.Concat(slot("a", ""), []byte{0, 0, 0, 0}, slot("b", ""), []byte{8, 0, 0, 0})
		if got, err := call(4, nil); err != nil || !bytes.Equal(got, want) {
			t.Fatalf("slots: %q, %v", got, err)
		}
	})
	// Change the database from another connection while the prepared
	// statements are live. Neither error should end the plugin session.
	if sqlite, err := exec.LookPath("sqlite3"); err == nil {
		sql := func(query string) {
			t.Helper()
			cmd := exec.CommandContext(t.Context(), sqlite, filepath.Join(dir, "saves.db"), query)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("sqlite3: %v\n%s", err, out)
			}
		}
		session(func(call func(uint32, []byte) ([]byte, error)) {
			var rejection *plugin.RemoteError
			sql("ALTER TABLE slots RENAME TO offline")
			if _, err := call(3, []byte("b")); !errors.As(err, &rejection) || rejection.Message == "no such slot" {
				t.Errorf("database error reported as a missing save: %v", err)
			}
			sql("ALTER TABLE offline RENAME TO slots")
			sql("INSERT INTO slots VALUES ('limit', zeroblob(1048576)), ('big', zeroblob(1048577))")
			if got, err := call(3, []byte("limit")); err != nil || len(got) != plugin.MaxPayload {
				t.Fatalf("save at payload limit: %d bytes, %v", len(got), err)
			}
			if _, err := call(3, []byte("big")); !errors.As(err, &rejection) || rejection.Message != "save too large" {
				t.Errorf("oversized save: %v", err)
			}
			// 15,000 records of 72 bytes exceed the one MiB reply limit.
			sql(`WITH RECURSIVE ids(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM ids WHERE n<15000)
				INSERT INTO slots SELECT printf('%064d',n), zeroblob(1) FROM ids`)
			if _, err := call(4, nil); !errors.As(err, &rejection) || rejection.Message != "slot list too large" {
				t.Errorf("oversized slot list: %v", err)
			}
			if got, err := call(3, []byte("b")); err != nil || string(got) != "new\x00save" {
				t.Fatalf("could not read a valid slot after errors: %q, %v", got, err)
			}
		})
	}
}
