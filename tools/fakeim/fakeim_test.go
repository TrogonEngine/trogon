//go:build linux

package main

import (
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// pair returns a fakeim connection and the compositor's end of it.
func pair(t *testing.T) (*conn, *conn) {
	t.Helper()
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	wrap := func(fd int) *conn {
		f := os.NewFile(uintptr(fd), "pair")
		c, err := net.FileConn(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		return &conn{c: c.(*net.UnixConn), nextID: displayID}
	}
	return wrap(fds[0]), wrap(fds[1])
}

func TestWire(t *testing.T) {
	a, b := pair(t)
	if err := a.send(7, 3, uint32(1), int32(-2), "abc", "", "four"); err != nil {
		t.Fatal(err)
	}
	if err := a.send(7, 3, 1.5); err == nil {
		t.Fatal("float argument accepted")
	}
	msg, err := b.read()
	if err != nil || msg.object != 7 || msg.opcode != 3 {
		t.Fatal(msg, err)
	}
	d := &decoder{b: msg.args}
	if d.uint() != 1 || d.int() != -2 || d.string() != "abc" || d.string() != "" || d.string() != "four" || d.err != nil || len(d.b) != 0 {
		t.Fatalf("decoded %v, %d bytes left", d.err, len(d.b))
	}
	// Truncated arguments are reported, not read past.
	d = &decoder{b: []byte{9, 0, 0, 0, 'x'}}
	if d.string() != "" || d.err == nil {
		t.Fatal("truncated string")
	}
	d = &decoder{}
	if d.uint() != 0 || d.err == nil {
		t.Fatal("truncated uint")
	}
	// A header shorter than itself is an error.
	if _, err := b.c.Write([]byte{1, 0, 0, 0, 0, 0, 4, 0}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.read(); err == nil {
		t.Fatal("short message accepted")
	}
	if a.newID() != displayID+1 {
		t.Fatal("ids")
	}
}

// event builds an event as the compositor sends it.
func event(t *testing.T, object uint32, opcode uint16, args ...any) message {
	t.Helper()
	x, y := pair(t)
	if err := x.send(object, opcode, args...); err != nil {
		t.Fatal(err)
	}
	m, err := y.read()
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestHandleAndCommands(t *testing.T) {
	c, peer := pair(t)
	logPath := filepath.Join(t.TempDir(), "im.log")
	f, err := os.Create(logPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	m := &im{c: c, logf: f}
	registry := c.newID() // as wl_display.get_registry allocates it

	if err := m.command("commit x"); err == nil {
		t.Fatal("command without a context")
	}
	m.handle(registry, event(t, registry, 0, uint32(5), "wl_seat", uint32(7)))
	m.handle(registry, event(t, registry, 0, uint32(9), "zwp_input_method_v1", uint32(1)))
	bind, err := peer.read()
	if err != nil || bind.object != registry || bind.opcode != 0 || m.method == 0 {
		t.Fatal("no bind", bind, err)
	}
	m.handle(registry, event(t, displayID, 1, uint32(3))) // delete_id
	m.handle(registry, event(t, m.method, 0, uint32(40)))
	ctx := uint32(40)
	m.handle(registry, event(t, ctx, 0, "給水", uint32(6), uint32(0)))
	m.handle(registry, event(t, ctx, 1))
	m.handle(registry, event(t, ctx, 2, uint32(0x80), uint32(8)))
	m.handle(registry, event(t, ctx, 4, uint32(3)))
	m.handle(registry, event(t, ctx, 5, "ja"))
	m.handle(registry, message{object: ctx, opcode: 0}) // truncated

	expect := func(opcode uint16, args ...any) {
		t.Helper()
		got, err := peer.read()
		want := event(t, ctx, opcode, args...)
		if err != nil || got.object != ctx || got.opcode != opcode || string(got.args) != string(want.args) {
			t.Fatalf("request %+v, want %+v (%v)", got, want, err)
		}
	}
	for _, tc := range []struct {
		line string
		fail bool
	}{
		{"preedit 6 きゅう", false},
		{"commit 給水", false},
		{"cancel", false},
		{"delete -3 3", false},
		{"preedit x y", true},
		{"delete x", true},
		{"jump", true},
	} {
		if err := m.command(tc.line); (err != nil) != tc.fail {
			t.Fatalf("%q: %v", tc.line, err)
		}
	}
	expect(ctxPreeditCursor, int32(6))
	expect(ctxPreeditString, uint32(3), "きゅう", "きゅう")
	expect(ctxCommitString, uint32(3), "給水")
	expect(ctxPreeditString, uint32(3), "", "")
	expect(ctxDeleteSurround, int32(-3), uint32(3))

	m.handle(registry, event(t, m.method, 1, uint32(41))) // another context
	if m.context != ctx {
		t.Fatal("deactivating another context cleared ours")
	}
	if destroy, err := peer.read(); err != nil || destroy.object != 41 || destroy.opcode != 0 {
		t.Fatal("no destroy", destroy, err)
	}
	m.handle(registry, event(t, m.method, 1, ctx))
	if m.context != 0 {
		t.Fatal("context still active")
	}
	b, _ := os.ReadFile(logPath)
	for _, want := range []string{"bound zwp_input_method_v1 v1", "activate", `surrounding "給水" 6 0`, "reset", "content_type 0x80 8", "commit_state 3", "preferred_language ja", "command commit 給水", "deactivate"} {
		if !strings.Contains(string(b), want+"\n") {
			t.Errorf("log lacks %q:\n%s", want, b)
		}
	}
}

func TestConnect(t *testing.T) {
	dir := t.TempDir()
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(dir, "wl"), Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	t.Setenv("WAYLAND_SOCKET", "")
	t.Setenv("XDG_RUNTIME_DIR", dir)
	t.Setenv("WAYLAND_DISPLAY", "wl")
	c, err := connect()
	if err != nil {
		t.Fatal(err)
	}
	c.c.Close()
	t.Setenv("WAYLAND_DISPLAY", filepath.Join(dir, "missing"))
	if _, err := connect(); err == nil {
		t.Fatal("connected to a missing socket")
	}
	t.Setenv("WAYLAND_SOCKET", "x")
	if _, err := connect(); err == nil {
		t.Fatal("bad WAYLAND_SOCKET accepted")
	}
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(fds[1])
	t.Setenv("WAYLAND_SOCKET", strconv.Itoa(fds[0]))
	if c, err = connect(); err != nil {
		t.Fatal(err)
	}
	c.c.Close()
}

// TestRun serves a connection whose compositor activates the input method,
// then takes a command from the control FIFO and ends at hang-up.
func TestRun(t *testing.T) {
	c, peer := pair(t)
	dir := t.TempDir()
	ctl, logPath := filepath.Join(dir, "ctl"), filepath.Join(dir, "im.log")
	if err := syscall.Mkfifo(ctl, 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- run(c, logPath, ctl) }()
	get, err := peer.read()
	if err != nil || get.object != displayID || get.opcode != 1 {
		t.Fatal("no get_registry", get, err)
	}
	registry := (&decoder{b: get.args}).uint()
	if err := peer.send(registry, 0, uint32(1), "zwp_input_method_v1", uint32(1)); err != nil {
		t.Fatal(err)
	}
	bind, err := peer.read()
	if err != nil {
		t.Fatal(err)
	}
	d := &decoder{b: bind.args}
	d.uint()
	d.string()
	d.uint()
	method := d.uint()
	if err := peer.send(method, 0, uint32(50)); err != nil { // activate
		t.Fatal(err)
	}
	// fakeim logs "activate" after it records the context, so a command
	// written after that line appears is served.
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		b, _ := os.ReadFile(logPath)
		if strings.Contains(string(b), "activate\n") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("activation not handled:\n%s", b)
		}
	}
	if err := os.WriteFile(ctl, []byte("commit 水\n"), 0); err != nil {
		t.Fatal(err)
	}
	got, err := peer.read()
	if err != nil || got.object != 50 || got.opcode != ctxCommitString {
		t.Fatal("no commit", got, err)
	}
	peer.c.Close()
	if err := <-done; err == nil {
		t.Fatal("run survived hang-up")
	}
	if err := run(c, filepath.Join(dir, "missing", "log"), ""); err == nil {
		t.Fatal("unwritable log accepted")
	}
	c2, _ := pair(t)
	if err := run(c2, "", filepath.Join(dir, "missing")); err == nil {
		t.Fatal("missing control FIFO accepted")
	}
}
