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
	"sync"
	"testing"
	"time"

	"github.com/trogonengine/core"
	"github.com/trogonengine/trogon"
	"github.com/trogonengine/trogon/plugin"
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
		if op == 1 {
			if mode == "ignore-exit" {
				time.Sleep(time.Minute)
			}
			os.Exit(0)
		}
	}
}

func peer(t *testing.T, mode string) (*plugin.Process, *core.App) {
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

func TestForeignPlugins(t *testing.T) {
	for _, tc := range []struct {
		name, compiler string
		args           []string
	}{
		{"Rust", "rustc", []string{"--edition=2021", "examples/rust/main.rs"}},
		{"C++", "c++", []string{"-std=c++17", "examples/cpp/main.cpp"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			compiler, err := exec.LookPath(tc.compiler)
			if err != nil {
				t.Skipf("%s missing", tc.compiler)
			}
			exe := filepath.Join(t.TempDir(), "pick-goal")
			if runtime.GOOS == "windows" {
				exe += ".exe"
			}
			if out, err := exec.CommandContext(t.Context(), compiler, append(tc.args, "-o", exe)...).CombinedOutput(); err != nil {
				t.Fatalf("compile: %v\n%s", err, out)
			}
			p, err := plugin.New(plugin.Config{ID: "game.pick-goal", Path: exe})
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
			var rejection *plugin.RemoteError
			if _, err := p.Call(app.Context(), 2, []byte{0, 0}); !errors.As(err, &rejection) || rejection.Message != "no goal" {
				t.Fatalf("rejection: %v", err)
			}
			got, err := p.Call(app.Context(), 2, []byte{0, 10, 13, 255, 255})
			if err != nil || !bytes.Equal(got, []byte{3, 0, 0, 0}) {
				t.Fatalf("goal: %x, %v", got, err)
			}
		})
	}
}
