//go:build linux && !race

package plugin_test

import (
	"encoding/binary"
	"os"
	"strconv"
	"syscall"
	"testing"

	"github.com/trogonengine/trogon/content/plugin"
	"github.com/trogonengine/trogon/foundation/core"
)

func TestLimitedChild(t *testing.T) {
	if os.Getenv("TROGON_TEST_LIMIT") == "" {
		return
	}
	err := plugin.Serve(os.Stdin, os.Stdout, func(op uint32, _ []byte) ([]byte, error) {
		var limit syscall.Rlimit
		if syscall.Getrlimit(syscall.RLIMIT_AS, &limit) != nil || limit.Cur != limit.Max {
			os.Exit(31)
		}
		if op == 3 || op == 4 {
			// Reserve only virtual pages. This exercises kernel refusal without
			// consuming physical memory or inducing system-wide memory pressure.
			n := uint64(2) << 30
			buf, err := syscall.Mmap(-1, 0, int(n), syscall.PROT_NONE, syscall.MAP_PRIVATE|syscall.MAP_ANON)
			if err == syscall.ENOMEM {
				if op == 3 {
					return []byte("ENOMEM"), nil
				}
				os.Exit(33)
			}
			if err != nil {
				os.Exit(32)
			}
			syscall.Munmap(buf)
		}
		return binary.LittleEndian.AppendUint64(nil, limit.Cur), nil
	})
	if err != nil {
		os.Exit(34)
	}
	os.Exit(0)
}

func TestPluginMemoryCeiling(t *testing.T) {
	if strconv.IntSize != 64 {
		t.Skip("64-bit virtual reservation")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	makeChild := func(id string, n uint64) *plugin.Process {
		p, err := plugin.New(plugin.Config{ID: id, Path: exe, Args: []string{"-test.run=^TestLimitedChild$"}, Env: []string{"TROGON_TEST_LIMIT=yes"}, MaxMemoryBytes: n, MaxResidentBytes: 128 << 20})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	small, large := makeChild("small", 2<<30), makeChild("large", 4<<30)
	app := core.NewApp(small, large)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	check := func(p *plugin.Process, op uint32, want uint64) {
		got, err := p.Call(t.Context(), op, nil)
		if err != nil || len(got) != 8 || binary.LittleEndian.Uint64(got) != want {
			t.Fatal(p.ID(), got, err)
		}
	}
	check(small, 2, 2<<30)
	check(large, 2, 4<<30)
	if res, err := small.Call(t.Context(), 3, nil); err != nil || string(res) != "ENOMEM" {
		t.Fatalf("kernel did not refuse allocation: %q %v", res, err)
	}
	if _, err := small.Call(t.Context(), 4, nil); err == nil {
		t.Fatal("allocation exceeded ceiling")
	}
	assertClosed(t, small)
	check(large, 3, 4<<30)
	if err := small.Restart(); err != nil {
		t.Fatal(err)
	}
	check(small, 2, 2<<30)
	if m, ok := small.Memory(); !ok || m.ResidentBytes == 0 || m.PeakResidentBytes > 128<<20 {
		t.Fatal("combined limits after restart", m, ok)
	}
}
