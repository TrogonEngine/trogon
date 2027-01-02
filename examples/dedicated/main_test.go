package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/trogonengine/trogon/network/netcode"
	"github.com/trogonengine/trogon/network/netcode/online"
)

// TestServerProcess runs this test binary as the server, plays against it
// over loopback UDP, and stops it with SIGTERM.
func TestServerProcess(t *testing.T) {
	if os.Getenv("TROGON_DEDICATED_SERVER") == "1" {
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM)
		defer stop()
		if err := run(ctx, strings.Fields(os.Getenv("TROGON_DEDICATED_ARGS")), os.Stdout); err != nil {
			t.Fatal(err)
		}
		return
	}
	if testing.Short() {
		t.Skip("real-time UDP session with a second process")
	}
	socket, err := netcode.ListenUDP("127.0.0.1:0")
	if err != nil {
		if errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) {
			t.Skipf("no loopback UDP here: %v", err)
		}
		t.Fatal(err)
	}
	defer socket.Close()
	dir := t.TempDir()
	me := netcode.GenerateKey()
	players := filepath.Join(dir, "players.txt")
	other := netcode.GenerateKey().Public()
	if err := os.WriteFile(players, []byte(me.Public().String()+"\n# a friend\n"+other.String()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestServerProcess$")
	cmd.Env = append(os.Environ(), "TROGON_DEDICATED_SERVER=1", "TROGON_DEDICATED_ARGS=-listen 127.0.0.1:0 -tickrate 60 -key "+
		filepath.Join(dir, "server.key")+" -players "+players+" -introducer-secret "+filepath.Join(dir, "secret.key")+" -relay")
	var logs bytes.Buffer
	cmd.Stderr = &logs
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill() }()
	lines := bufio.NewScanner(stdout)
	var host netip.AddrPort
	var hostKey netcode.PublicKey
	for lines.Scan() {
		if f := strings.Fields(lines.Text()); len(f) == 3 && f[0] == "ready" {
			host = netip.MustParseAddrPort(f[1])
			copy(hostKey[:], mustHex(t, f[2]))
			break
		}
	}
	if !host.IsValid() {
		t.Fatalf("no ready line; log:\n%s", logs.String())
	}
	go func() {
		for lines.Scan() {
		}
	}()

	app, s, _, err := NewGame(3, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	end, err := netcode.NewEndpoint(socket, netcode.Config{Key: me, Protocol: Protocol, Timeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	g, err := online.New(online.Config{Session: s, Endpoint: end, Keys: []netcode.PublicKey{hostKey, me.Public(), other}, Local: 1, Host: host, Match: Match})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	play := func(d time.Duration, until func() bool) {
		t.Helper()
		frame := time.NewTicker(time.Second / 60)
		defer frame.Stop()
		for end := time.Now().Add(d); time.Now().Before(end) && !until(); <-frame.C {
			now := time.Since(start)
			if err := app.SetTickDriver(g.Driver(func() time.Duration { return now }, func() []byte { return []byte{1} })); err != nil {
				t.Fatal(err)
			}
			app.Clock().RequestTicks(1)
			if err := app.FrameUpdate(0); err != nil {
				t.Fatal(err)
			}
		}
	}
	play(5*time.Second, func() bool { return g.Connected(0) && s.Confirmed() > 60 })
	if !g.Connected(0) || s.Confirmed() <= 60 {
		t.Fatalf("did not play with the server; log:\n%s", logs.String())
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	gone := time.Now()
	play(time.Second, func() bool { return !g.Connected(0) })
	if g.Connected(0) || time.Since(gone) > 500*time.Millisecond {
		t.Error("the player did not hear that the server stopped")
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("the server ended with %v; log:\n%s", err, logs.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the server did not stop")
	}
	if !strings.Contains(logs.String(), "shutting down") {
		t.Errorf("log:\n%s", logs.String())
	}
}

// A player who comes after the server has dropped the first commands is let in
// with a snapshot, also when no file saves the match.
func TestLateJoin(t *testing.T) {
	if testing.Short() {
		t.Skip("the server runs for eight seconds first")
	}
	socket, err := netcode.ListenUDP("127.0.0.1:0")
	if errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) {
		t.Skipf("no loopback UDP here: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer socket.Close()
	dir, me := t.TempDir(), netcode.GenerateKey()
	players := filepath.Join(dir, "players.txt")
	if err := os.WriteFile(players, []byte(me.Public().String()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	const rate = 1000 // to get there sooner
	ctx, stop := context.WithCancel(t.Context())
	out, in := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := run(ctx, []string{"-listen", "127.0.0.1:0", "-tickrate", fmt.Sprint(rate), "-key", filepath.Join(dir, "server.key"), "-players", players}, in)
		in.CloseWithError(io.EOF)
		done <- err
	}()
	defer func() {
		stop()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	var address, key string
	if _, err := fmt.Fscanf(out, "ready %s %s\n", &address, &key); err != nil {
		t.Fatal(err)
	}
	time.Sleep((online.DefaultHistoryTicks + rate/2) * time.Second / rate)

	app, s, p, err := NewGame(2, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	end, err := netcode.NewEndpoint(socket, netcode.Config{Key: me, Protocol: Protocol})
	if err != nil {
		t.Fatal(err)
	}
	cfg := online.Config{Session: s, Endpoint: end, Keys: []netcode.PublicKey{netcode.PublicKey(mustHex(t, key)), me.Public()}, Local: 1, Host: netip.MustParseAddrPort(address), Match: Match}
	p.snapshots(&cfg)
	g, err := online.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := app.SetTickDriver(g.Driver(func() time.Duration { return time.Since(start) }, func() []byte { return []byte{1} })); err != nil {
		t.Fatal(err)
	}
	for !g.Connected(0) || s.Confirmed() <= online.DefaultHistoryTicks {
		if time.Since(start) > 5*time.Second {
			t.Fatalf("connected %v, confirmed tick %d", g.Connected(0), s.Confirmed())
		}
		app.Clock().RequestTicks(1)
		if err := app.FrameUpdate(0); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond)
	}
}

func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestIssueToken(t *testing.T) {
	var out bytes.Buffer
	secret := filepath.Join(t.TempDir(), "secret.key")
	if err := run(context.Background(), []string{"-introducer-secret", secret, "-issue-token", "lobby"}, &out); err != nil {
		t.Fatal(err)
	}
	if len(strings.TrimSpace(out.String())) != 80 {
		t.Errorf("token %q", out.String())
	}
	if run(context.Background(), []string{"-issue-token", "lobby"}, &out) == nil {
		t.Error("a token without secret")
	}
	// A room's name has 16 bytes. Cut short, two rooms would share a token.
	out.Reset()
	if run(context.Background(), []string{"-introducer-secret", secret, "-issue-token", "friday-friends-1"}, &out) != nil {
		t.Error("no token for a room of 16 bytes")
	}
	out.Reset()
	if err := run(context.Background(), []string{"-introducer-secret", secret, "-issue-token", "friday-friends-10"}, &out); err == nil || out.Len() > 0 {
		t.Errorf("a room of 17 bytes: %v, token %q", err, out.String())
	}
}
