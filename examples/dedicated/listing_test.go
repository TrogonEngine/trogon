package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/trogonengine/trogon/network/netcode"
	"github.com/trogonengine/trogon/network/netcode/server"
	"github.com/trogonengine/trogon/network/netcode/services/directory"
)

func TestListingFlags(t *testing.T) {
	for _, f := range []listingFlags{
		{name: "Game"},
		{name: "Tally", region: "eu"},
		{name: "Tally", advertise: "127.0.0.1:0"},
		{listen: "127.0.0.1:0", advertise: "bad-address"},
	} {
		err := f.serve(t.Context(), server.Config{}, io.Discard)
		if err == nil || !strings.HasPrefix(err.Error(), "-") {
			t.Fatalf("flags %+v: %v", f, err)
		}
	}
}

func requireLoopback(t *testing.T, err error) {
	t.Helper()
	if errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) {
		t.Skipf("no loopback here: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func TestDirectoryCLI(t *testing.T) {
	if testing.Short() {
		t.Skip("UDP game and HTTP browser over loopback")
	}
	root := t.TempDir()
	players := filepath.Join(root, "players.txt")
	if err := os.WriteFile(players, []byte(netcode.GenerateKey().Public().String()+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{
		"-key", filepath.Join(root, "server.key"), "-players", players, "-listen", "127.0.0.1:0",
		"-directory", "127.0.0.1:0", "-name", "Friday game", "-region", "eu",
		"-advertise", "127.0.0.1:0",
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	out := make(outputLines, 2)
	done := make(chan error, 1)
	go func() { done <- run(ctx, args, out); close(done) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	line := func() []string {
		t.Helper()
		select {
		case text := <-out:
			return strings.Fields(text)
		case err := <-done:
			requireLoopback(t, err)
			t.Fatal("stopped before startup completed")
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		return nil
	}
	ready, web := line(), line()
	if len(ready) != 3 || ready[0] != "ready" || len(web) != 2 || web[0] != "directory" {
		t.Fatal("unexpected startup lines", ready, web)
	}
	addr, err := netip.ParseAddrPort(ready[1])
	if err != nil || addr.Port() == 0 {
		t.Fatal("game address", ready[1], err)
	}
	client := directory.Client{URL: web[1]}
	got, err := client.List(ctx, directory.Filter{Match: Match, Region: "eu", OpenOnly: true})
	if err != nil || len(got) != 1 {
		t.Fatal(got, err)
	}
	if s := got[0]; s.Name != "Friday game" || s.Addr != addr || s.Key.String() != ready[2] ||
		s.Players != 0 || s.Capacity != 1 || s.Region != "eu" || s.Match != Match {
		t.Fatal("bad listing", s)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	// Both ports must be available for the next game.
	listener, err := net.Listen("tcp", strings.TrimPrefix(web[1], "http://"))
	if err != nil {
		t.Fatal("HTTP listener still bound", err)
	}
	listener.Close()
	socket, err := netcode.ListenUDP(addr.String())
	if err != nil {
		t.Fatal("game still bound", err)
	}
	socket.Close()
}

type outputLines chan string

func (out outputLines) Write(p []byte) (int, error) {
	out <- string(p)
	return len(p), nil
}

func TestDirectoryBindFailure(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	requireLoopback(t, err)
	defer ln.Close()
	flags := listingFlags{listen: ln.Addr().String()}
	if err := flags.serve(t.Context(), server.Config{}, io.Discard); err == nil || !strings.Contains(err.Error(), "-directory") {
		t.Fatalf("expected HTTP bind failure, got %v", err)
	}
}
